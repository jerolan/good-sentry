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

// Keep at most one batch in memory per output. The temporary files also
// let us check the last summary before exposing any part of the day.
type dailyBatch[T any] struct {
	archive *stagedArchive[T]
	rows    []T
	bytes   int
	count   int64
}

func (b *dailyBatch[T]) add(row T, size int) error {
	b.count++
	if b.archive == nil {
		return nil
	}
	b.rows = append(b.rows, row)
	b.bytes += size
	if len(b.rows) >= 8192 || b.bytes >= 4<<20 {
		return b.flush()
	}
	return nil
}

func (b *dailyBatch[T]) flush() error {
	if len(b.rows) == 0 {
		return nil
	}
	if err := b.archive.write(b.rows); err != nil {
		return err
	}
	clear(b.rows)
	b.rows = b.rows[:0]
	b.bytes = 0
	return b.archive.writer.Flush()
}

func (b *dailyBatch[T]) publish() error {
	if b.archive == nil || b.count == 0 {
		return nil
	}
	if err := b.flush(); err != nil {
		return err
	}
	return b.archive.publish()
}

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
	var rows dailyBatch[spanFileRow]
	var totals dailyBatch[hourlySpan]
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
	keyBytes := 0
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
			if seen != nil {
				keyBytes += len(row.TransactionID) + len(row.SpanID)
				if len(seen) >= 100000 || keyBytes > 32<<20 {
					return false, errors.New("historical span index exceeds local compaction capacity")
				}
				key := spanKey{row.ProjectID, row.TransactionID, row.SpanID}
				if seen[key] {
					return false, errors.New("overlapping historical span fragments")
				}
				seen[key] = true
			}
			return false, rows.add(row, len(row.Transaction)+len(row.SpanID)+len(row.TransactionID)+len(row.Op)+len(row.Description))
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
