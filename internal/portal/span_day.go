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

var hourlySchema = parquet.SchemaOf(hourlySpan{})

// Validate both inputs before linking either output. Readers prefer a sealed
// day over its hours, so even an interrupted pair can be retried in place.
func (reader archiveReader) compactDay(org int32, hours []time.Time, raw, summary string, rawDone, summaryDone bool) error {
	// Older archives can also have chunks directly under the date.
	// Leave those days readable until every file can be included.
	expected := make(map[string]bool, len(hours))
	for _, hour := range hours {
		expected[hour.Format("15")+".parquet"] = true
	}
	for _, dir := range []string{raw, summary} {
		entries, err := fs.ReadDir(reader.root.FS(), dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".parquet") && !expected[entry.Name()] {
				return errors.New("unmatched file in span day")
			}
		}
	}
	var rows []spanFileRow
	var totals []hourlySpan
	bytes := 0
	limit := errors.New("day exceeds local compaction capacity")
	for _, hour := range hours {
		name := hour.Format("15") + ".parquet"
		start := len(rows)
		_, err := readArchiveFile(reader, filepath.Join(raw, name), spanFileSchema, func(row spanFileRow) (bool, error) {
			if row.OrganizationID != org || !time.UnixMicro(row.Timestamp).UTC().Truncate(time.Hour).Equal(hour) {
				return false, errors.New("unexpected span scope in daily archive")
			}
			bytes += len(row.Transaction) + len(row.SpanID) + len(row.TransactionID) + len(row.Op) + len(row.Description)
			if len(rows) >= 100000 || bytes > 32<<20 {
				return false, limit
			}
			rows = append(rows, row)
			return false, nil
		})
		if err != nil {
			return err
		}
		remaining := int64(len(rows) - start)
		if remaining == 0 {
			return errors.New("empty span hour")
		}
		_, err = readArchiveFile(reader, filepath.Join(summary, name), hourlySchema, func(row hourlySpan) (bool, error) {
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
	if !rawDone {
		if err := writeSpanFile(reader.root, filepath.Dir(raw), raw+".parquet", rows); err != nil {
			return err
		}
	}
	if !summaryDone {
		return writeSpanFile(reader.root, filepath.Dir(summary), summary+".parquet", totals)
	}
	return nil
}
