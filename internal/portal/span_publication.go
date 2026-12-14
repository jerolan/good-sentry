package portal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/parquet-go/parquet-go"
	parquetzstd "github.com/parquet-go/parquet-go/compress/zstd"
)

// Preserve the archive's column order for readers combining chunks by position.
type spanFileRow struct {
	OrganizationID int32   `parquet:"organization_id"`
	ProjectID      int32   `parquet:"project_id"`
	Transaction    string  `parquet:"transaction_name"`
	SpanID         string  `parquet:"span_id"`
	TransactionID  string  `parquet:"transaction_id"`
	Op             string  `parquet:"op"`
	Description    string  `parquet:"description"`
	Duration       float64 `parquet:"duration"`
	Timestamp      int64   `parquet:"timestamp,timestamp(microsecond:local)"`
}

type pendingSpan struct {
	ID  uuid.UUID
	Row spanFileRow
}

// RunSpanPublication drains eligible rows in the ordinary server process.
func RunSpanPublication(ctx context.Context, db *pgxpool.Pool, directory string) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	var nextCompaction time.Time
	for {
		if err := publishSpanPage(ctx, db, directory); err != nil && ctx.Err() == nil {
			log.Print("Span archive publication failed. Pending rows retained.")
		}
		if now := time.Now().UTC(); !now.Before(nextCompaction) {
			if err := compactSpanHours(ctx, directory, now); err != nil && ctx.Err() == nil && !errors.Is(err, os.ErrNotExist) {
				log.Print("Span compaction did not finish. Original files retained.")
			}
			nextCompaction = now.Add(time.Minute)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func publishSpanPage(ctx context.Context, db *pgxpool.Pool, directory string) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id::text,organization_id,project_id,transaction_name,span_id,
 transaction_id,op,description,duration,timestamp
 FROM performance_spanstaging
 WHERE uuid_extract_timestamp(id) < now()-interval '5 minutes'
 ORDER BY id,organization_id LIMIT 512 FOR UPDATE`)
		if err != nil {
			return err
		}
		type key struct {
			org  int32
			hour int64
		}
		batches := make(map[key][]pendingSpan)
		for rows.Next() {
			var id string
			var row spanFileRow
			var stamp time.Time
			if err := rows.Scan(&id, &row.OrganizationID, &row.ProjectID, &row.Transaction, &row.SpanID,
				&row.TransactionID, &row.Op, &row.Description, &row.Duration, &stamp); err != nil {
				rows.Close()
				return err
			}
			serverID, err := uuid.Parse(id)
			if err != nil {
				rows.Close()
				return err
			}
			row.Timestamp = stamp.UnixMicro()
			k := key{row.OrganizationID, stamp.Truncate(time.Hour).Unix()}
			batches[k] = append(batches[k], pendingSpan{serverID, row})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(batches) == 0 {
			return nil
		}
		root, err := os.OpenRoot(directory)
		if err != nil {
			return err
		}
		defer root.Close()
		for k, batch := range batches {
			n, err := publishSpanChunk(root, batch)
			if err != nil {
				return err
			}
			ids := make([]string, n)
			for i := range ids {
				ids[i] = batch[i].ID.String()
			}
			tag, err := tx.Exec(ctx, `DELETE FROM performance_spanstaging WHERE organization_id=$1 AND id=ANY($2::text[]::uuid[])`, k.org, ids)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != int64(n) {
				return errors.New("span staging changed during publication")
			}
		}
		return nil
	})
}

func publishSpanChunk(root *os.Root, batch []pendingSpan) (int, error) {
	first := batch[0]
	hour := time.UnixMicro(first.Row.Timestamp).UTC().Truncate(time.Hour)
	day := filepath.Join("cold_storage", "performance_spans", "org_"+strconv.Itoa(int(first.Row.OrganizationID)), hour.Format("20060102"))
	directory := filepath.Join(day, hour.Format("15"))
	// A sealed file still wins on reads. Preserve late arrivals in a
	// separate chunk, without replacing the published hour or day.
	for _, sealed := range []string{day + ".parquet", directory + ".parquet"} {
		if err := checkSealedSpanFile(root, sealed); err != nil {
			return 0, err
		}
	}
	if err := root.MkdirAll(directory, 0755); err != nil {
		return 0, err
	}
	data := make([]spanFileRow, len(batch))
	for i, item := range batch {
		if item.Row.OrganizationID != first.Row.OrganizationID || !time.UnixMicro(item.Row.Timestamp).UTC().Truncate(time.Hour).Equal(hour) {
			return 0, errors.New("mixed span archive scope")
		}
		data[i] = item.Row
	}
	// The first staging ID remains stable across a crash between publication and
	// database commit. More rows may have become eligible in the meantime.
	path := filepath.Join(directory, "chunk_"+first.ID.String()+".parquet")
	n := len(data)
	if file, err := root.Open(path); err == nil {
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			return 0, err
		}
		if !info.Mode().IsRegular() {
			return 0, errors.New("invalid span chunk")
		}
		stored, err := parquet.OpenFile(file, info.Size())
		if err != nil {
			return 0, err
		}
		if stored.NumRows() <= 0 || stored.NumRows() > int64(len(data)) {
			return 0, errors.New("unexpected span chunk size")
		}
		n = int(stored.NumRows())
		previous := make([]spanFileRow, n)
		reader := parquet.NewGenericReader[spanFileRow](stored)
		defer reader.Close()
		count, err := reader.Read(previous)
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		if count != n || !slices.Equal(previous, data[:n]) {
			return 0, errors.New("span chunk differs from pending records")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, err
	} else if err := writeSpanFile(root, directory, path, data); err != nil {
		return 0, err
	}
	dir, err := root.Open(directory)
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return 0, err
	}
	return n, nil
}

// A staged archive stays invisible to readers until every input is valid.
type stagedArchive[T any] struct {
	root      *os.Root
	file      *os.File
	writer    *parquet.GenericWriter[T]
	tmp, path string
}

func stageArchive[T any](root *os.Root, directory, path string) (*stagedArchive[T], error) {
	tmp := filepath.Join(directory, "."+uuid.NewString()+".tmp")
	file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return nil, err
	}
	writer := parquet.NewGenericWriter[T](file, parquet.Compression(&parquetzstd.Codec{Concurrency: 1}))
	return &stagedArchive[T]{root: root, file: file, writer: writer, tmp: tmp, path: path}, nil
}

func (a *stagedArchive[T]) discard() {
	a.file.Close()
	a.root.Remove(a.tmp)
}

func (a *stagedArchive[T]) write(data []T) error {
	n, err := a.writer.Write(data)
	if err != nil {
		return err
	}
	if n != len(data) {
		return fmt.Errorf("incomplete archive write of %d spans", n)
	}
	return nil
}

func (a *stagedArchive[T]) publish() error {
	if err := a.writer.Close(); err != nil {
		return err
	}
	if err := a.file.Sync(); err != nil {
		return err
	}
	if err := a.file.Close(); err != nil {
		return err
	}
	return a.root.Link(a.tmp, a.path)
}

func writeSpanFile[T any](root *os.Root, directory, path string, data []T) error {
	a, err := stageArchive[T](root, directory, path)
	if err != nil {
		return err
	}
	defer a.discard()
	if err := a.write(data); err != nil {
		return err
	}
	return a.publish()
}

func checkSealedSpanFile(root *os.Root, path string) error {
	info, err := root.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("invalid consolidated span file")
	}
	file, err := root.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	stored, err := parquet.OpenFile(file, info.Size(), parquet.SkipBloomFilters(true), parquet.SkipPageIndex(true))
	if err != nil {
		return err
	}
	for _, field := range spanSchema.Fields() {
		if _, ok := stored.Schema().Lookup(field.Name()); !ok {
			return fmt.Errorf("missing consolidated span column %q", field.Name())
		}
	}
	_, err = parquet.Convert(spanSchema, stored.Schema())
	return err
}

func (row spanFileRow) textBytes() int {
	return len(row.Transaction) + len(row.SpanID) + len(row.TransactionID) + len(row.Op) + len(row.Description)
}

// Keep at most one batch in memory per output. The temporary files also
// let us check the last summary before exposing any part of the day.
type spanBatch[T any] struct {
	archive *stagedArchive[T]
	rows    []T
	bytes   int
	count   int64
}

func (b *spanBatch[T]) add(row T, size int) error {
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

func (b *spanBatch[T]) flush() error {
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

func (b *spanBatch[T]) publish() error {
	if b.archive == nil || b.count == 0 {
		return nil
	}
	if err := b.flush(); err != nil {
		return err
	}
	return b.archive.publish()
}
