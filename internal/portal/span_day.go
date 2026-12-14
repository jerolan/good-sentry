package portal

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/parquet-go/parquet-go"
)

func (reader archiveReader) dayExists(path string) (bool, error) {
	info, err := reader.root.Lstat(path + ".parquet")
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("invalid daily span archive")
	}
	return true, nil
}

func historicalSpanChunk(name string) bool {
	return strings.HasSuffix(name, ".parquet") && (strings.HasPrefix(name, "chunk_") || strings.HasPrefix(name, "legacy_chunk_"))
}

var hourlySchema = parquet.SchemaOf(hourlySpan{})

// Validate both inputs before linking either output. Readers prefer a sealed
// day over its hours, so even an interrupted pair can be retried in place.
func (reader archiveReader) compactDay(org int32, day time.Time, hours []time.Time, raw, summary string, rawDone, summaryDone bool) error {
	// Older raw fragments have no corresponding hourly summaries.
	var fragments []string
	expected := make(map[string]bool, len(hours))
	for _, hour := range hours {
		expected[hour.Format("15")+".parquet"] = true
	}
	for _, dir := range []string{raw, summary} {
		entries, err := fs.ReadDir(reader.root.FS(), dir)
		if dir == summary && len(hours) == 0 && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if dir == raw && historicalSpanChunk(entry.Name()) {
				fragments = append(fragments, entry.Name())
				continue
			}
			if strings.HasSuffix(entry.Name(), ".parquet") && !expected[entry.Name()] {
				return errors.New("unmatched file in span day")
			}
		}
	}
	var rows []spanFileRow
	var totals []hourlySpan
	bytes := 0
	limit := errors.New("day exceeds local compaction capacity")
	type spanKey struct {
		project           int32
		transaction, span string
	}
	var seen map[spanKey]bool
	if len(fragments) > 0 {
		seen = make(map[spanKey]bool)
	}
	readRows := func(name string, begin time.Time, width time.Duration) error {
		_, err := readArchiveFile(reader, filepath.Join(raw, name), spanFileSchema, func(row spanFileRow) (bool, error) {
			stamp := time.UnixMicro(row.Timestamp)
			if row.OrganizationID != org || stamp.Before(begin) || !stamp.Before(begin.Add(width)) {
				return false, errors.New("unexpected span scope in daily archive")
			}
			bytes += len(row.Transaction) + len(row.SpanID) + len(row.TransactionID) + len(row.Op) + len(row.Description)
			if len(rows) >= 100000 || bytes > 32<<20 {
				return false, limit
			}
			if seen != nil {
				key := spanKey{row.ProjectID, row.TransactionID, row.SpanID}
				if seen[key] {
					return false, errors.New("overlapping historical span fragments")
				}
				seen[key] = true
			}
			rows = append(rows, row)
			return false, nil
		})
		return err
	}
	for _, name := range fragments {
		if err := readRows(name, day, 24*time.Hour); err != nil {
			return err
		}
	}
	for _, hour := range hours {
		name := hour.Format("15") + ".parquet"
		start := len(rows)
		if err := readRows(name, hour, time.Hour); err != nil {
			return err
		}
		remaining := int64(len(rows) - start)
		if remaining == 0 {
			return errors.New("empty span hour")
		}
		_, err := readArchiveFile(reader, filepath.Join(summary, name), hourlySchema, func(row hourlySpan) (bool, error) {
			if row.Hour != hour.UnixMicro() || row.Count <= 0 || row.Count > remaining {
				return false, errors.New("unexpected hourly span summary")
			}
			remaining -= row.Count
			bytes += len(row.Transaction) + len(row.Op) + len(row.Description)
			if bytes > 32<<20 {
				return false, limit
			}
			totals = append(totals, row)
			return false, nil
		})
		if err != nil {
			return err
		}
		if remaining != 0 {
			return errors.New("incomplete hourly span summary")
		}
	}
	if err := reader.ctx.Err(); err != nil {
		return err
	}
	if !rawDone && len(rows) > 0 {
		if err := writeSpanFile(reader.root, filepath.Dir(raw), raw+".parquet", rows); err != nil {
			return err
		}
	}
	if !summaryDone && len(totals) > 0 {
		return writeSpanFile(reader.root, filepath.Dir(summary), summary+".parquet", totals)
	}
	return nil
}
