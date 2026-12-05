package portal

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/klauspost/compress/zstd"
	"github.com/parquet-go/parquet-go"
	parquetzstd "github.com/parquet-go/parquet-go/compress/zstd"
)

const maxArchivePageBytes = 64 << 20

var errLogArchiveBusy = errors.New("log archive request limit reached")

type logArchive struct {
	root  string
	slots chan struct{}
}

type archivedParquetLog struct {
	ID             string  `parquet:"id"`
	OrganizationID int64   `parquet:"organization_id"`
	ProjectID      int64   `parquet:"project_id"`
	TraceID        *string `parquet:"trace_id,optional"`
	SpanID         *string `parquet:"span_id,optional"`
	SeverityNumber *int16  `parquet:"severity_number,optional"`
	Level          int16   `parquet:"level"`
	Body           string  `parquet:"body"`
	Service        string  `parquet:"service"`
	Environment    string  `parquet:"environment"`
	Host           string  `parquet:"host"`
	Data           string  `parquet:"data"`
}

var archivedLogSchema = parquet.SchemaOf(archivedParquetLog{})

type archiveZstd struct {
	parquetzstd.Codec
	decoder *zstd.Decoder
}

func (c *archiveZstd) Decode(dst, src []byte) ([]byte, error) {
	return c.decoder.DecodeAll(src, dst[:0])
}

type archiveReader struct {
	ctx   context.Context
	root  *os.Root
	codec *archiveZstd
}

func (archive *logArchive) read(ctx context.Context, visit func(archiveReader) error) error {
	select {
	case archive.slots <- struct{}{}:
		defer func() { <-archive.slots }()
	default:
		return errLogArchiveBusy
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	root, err := os.OpenRoot(archive.root)
	if err != nil {
		return err
	}
	defer root.Close()
	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxArchivePageBytes))
	if err != nil {
		return err
	}
	defer decoder.Close()
	return visit(archiveReader{ctx: ctx, root: root, codec: &archiveZstd{decoder: decoder}})
}

func (archive *logArchive) detail(ctx context.Context, organizationID int64, id pgtype.UUID) (organizationLogRow, error) {
	if archive == nil || !id.Valid {
		return organizationLogRow{}, nil
	}
	millis := int64(binary.BigEndian.Uint64(id.Bytes[:8]) >> 16)
	day := time.UnixMilli(millis).UTC().Format("20060102")
	directory := filepath.Join(archiveOrganizationPath(organizationID), day)
	canonicalID := id.String()
	var result organizationLogRow
	err := archive.read(ctx, func(reader archiveReader) error {
		return readArchiveDay(reader, directory, archivedLogSchema, func(stored archivedParquetLog) (bool, error) {
			if stored.OrganizationID != organizationID || stored.ID != canonicalID {
				return false, nil
			}
			var err error
			result, err = stored.logRow(id)
			return true, err
		})
	})
	return result, err
}

func readArchiveDay[T any](reader archiveReader, directory string, schema *parquet.Schema, visit func(T) (bool, error)) error {
	// The completed daily file supersedes any earlier chunks for that day.
	_, err := readArchiveFile(reader, directory+".parquet", schema, visit)
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	chunks, err := reader.root.Open(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer chunks.Close()
	for {
		if err := reader.ctx.Err(); err != nil {
			return err
		}
		entries, listErr := chunks.ReadDir(32)
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".parquet") {
				continue
			}
			done, err := readArchiveFile(reader, filepath.Join(directory, entry.Name()), schema, visit)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || done {
				return err
			}
		}
		if errors.Is(listErr, io.EOF) {
			return nil
		}
		if listErr != nil {
			return listErr
		}
	}
}

func readArchiveFile[T any](reader archiveReader, path string, schema *parquet.Schema, visit func(T) (bool, error)) (bool, error) {
	if err := reader.ctx.Err(); err != nil {
		return false, err
	}
	input, err := reader.root.Open(path)
	if err != nil {
		return false, err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("log archive entry is not a regular file")
	}
	file, err := parquet.OpenFile(input, info.Size(), parquet.SkipBloomFilters(true), parquet.SkipPageIndex(true), parquet.FileCompressionCodecs(reader.codec))
	if err != nil {
		return false, err
	}
	for _, field := range schema.Fields() {
		if _, ok := file.Schema().Lookup(field.Name()); !ok {
			return false, fmt.Errorf("archive column %q is missing", field.Name())
		}
	}
	if _, err := parquet.Convert(schema, file.Schema()); err != nil {
		return false, err
	}
	rowsReader := parquet.NewGenericReader[T](file, schema)
	defer rowsReader.Close()
	var rows [32]T
	for {
		if err := reader.ctx.Err(); err != nil {
			return false, err
		}
		n, err := rowsReader.Read(rows[:])
		for _, stored := range rows[:n] {
			if done, err := visit(stored); done || err != nil {
				return done, err
			}
		}
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
}

func (stored archivedParquetLog) logRow(id pgtype.UUID) (organizationLogRow, error) {
	row := organizationLogRow{
		organizationLogDocument: organizationLogDocument{
			ID: id, ProjectID: stored.ProjectID, SeverityNumber: stored.SeverityNumber,
			Body: stored.Body, Service: stored.Service, Environment: stored.Environment, Host: stored.Host,
			Data: json.RawMessage(stored.Data),
		},
		level: stored.Level,
	}
	if stored.TraceID != nil {
		if err := row.TraceID.Scan(*stored.TraceID); err != nil {
			return organizationLogRow{}, err
		}
	}
	if stored.SpanID != nil {
		span, err := strconv.ParseInt(*stored.SpanID, 10, 64)
		if err != nil {
			return organizationLogRow{}, err
		}
		row.span = &span
	}
	if stored.Data == "" {
		row.Data = json.RawMessage("{}")
	}
	if !json.Valid(row.Data) {
		return organizationLogRow{}, errors.New("log archive data is not valid JSON")
	}
	return row, nil
}
