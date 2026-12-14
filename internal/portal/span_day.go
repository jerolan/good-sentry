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
	var rows spanBatch[spanFileRow]
	var totals spanBatch[hourlySpan]
	var err error
	if !rawDone {
		rows.archive, err = stageArchive[spanFileRow](reader.root, filepath.Dir(raw), raw+".parquet")
		if err != nil {
			return err
		}
		defer rows.archive.discard()
	}
	if !summaryDone && len(hours) > 0 {
		totals.archive, err = stageArchive[hourlySpan](reader.root, filepath.Dir(summary), summary+".parquet")
		if err != nil {
			return err
		}
		defer totals.archive.discard()
	}
	// Only mixed or historical days require an in-memory overlap index.
	// Charge each distinct identity for both strings and estimated map
	// storage. Keep the previous allowance for 32 MiB of IDs plus metadata.
	remainingIndexBytes := 48 << 20
	type spanKey struct {
		project           int32
		transaction, span string
	}
	var seen map[spanKey]struct{}
	if len(fragments) > 0 {
		seen = make(map[spanKey]struct{})
	}
	readRows := func(name string, begin time.Time, width time.Duration) error {
		_, err := readArchiveFile(reader, filepath.Join(raw, name), spanFileSchema, func(row spanFileRow) (bool, error) {
			stamp := time.UnixMicro(row.Timestamp)
			if row.OrganizationID != org || stamp.Before(begin) || !stamp.Before(begin.Add(width)) {
				return false, errors.New("unexpected span scope in daily archive")
			}
			if seen != nil {
				key := spanKey{row.ProjectID, row.TransactionID, row.SpanID}
				if _, exists := seen[key]; exists {
					return false, errors.New("overlapping historical span fragments")
				}
				remainingIndexBytes -= 96 + len(key.transaction) + len(key.span)
				if remainingIndexBytes < 0 {
					return false, errors.New("historical span index exceeds local compaction capacity")
				}
				seen[key] = struct{}{}
			}
			return false, rows.add(row, row.textBytes())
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
		start := rows.count
		if err := readRows(name, hour, time.Hour); err != nil {
			return err
		}
		remaining := rows.count - start
		if remaining == 0 {
			return errors.New("empty span hour")
		}
		_, err := readArchiveFile(reader, filepath.Join(summary, name), hourlySchema, func(row hourlySpan) (bool, error) {
			if row.Hour != hour.UnixMicro() || row.Count <= 0 || row.Count > remaining {
				return false, errors.New("unexpected hourly span summary")
			}
			remaining -= row.Count
			return false, totals.add(row, len(row.Transaction)+len(row.Op)+len(row.Description))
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
	if err := rows.publish(); err != nil {
		return err
	}
	return totals.publish()
}
