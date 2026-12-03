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

func (archive *logArchive) detail(ctx context.Context, organizationID int64, id pgtype.UUID) (organizationLogRow, error) {
	if archive == nil || !id.Valid {
		return organizationLogRow{}, nil
	}

	select {
	case archive.slots <- struct{}{}:
		defer func() { <-archive.slots }()
	default:
		return organizationLogRow{}, errLogArchiveBusy
	}

	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	root, err := os.OpenRoot(archive.root)
	if err != nil {
		return organizationLogRow{}, err
	}
	defer root.Close()

	decoder, err := zstd.NewReader(nil, zstd.WithDecoderConcurrency(1), zstd.WithDecoderMaxMemory(maxArchivePageBytes))
	if err != nil {
		return organizationLogRow{}, err
	}
	defer decoder.Close()
	codec := &archiveZstd{decoder: decoder}

	millis := int64(binary.BigEndian.Uint64(id.Bytes[:8]) >> 16)
	day := time.UnixMilli(millis).UTC().Format("20060102")
	directory := filepath.Join("cold_storage", "logs_logevent", "org_"+strconv.FormatInt(organizationID, 10), day)

	// The completed daily file supersedes any earlier chunks for that day.
	row, err := readArchivedLog(ctx, root, directory+".parquet", organizationID, id, codec)
	if !errors.Is(err, os.ErrNotExist) {
		return row, err
	}
	chunks, err := root.Open(directory)
	if errors.Is(err, os.ErrNotExist) {
		return organizationLogRow{}, nil
	}
	if err != nil {
		return organizationLogRow{}, err
	}
	defer chunks.Close()
	for {
		if err := ctx.Err(); err != nil {
			return organizationLogRow{}, err
		}
		entries, listErr := chunks.ReadDir(32)
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".parquet") {
				continue
			}
			row, err := readArchivedLog(ctx, root, filepath.Join(directory, entry.Name()), organizationID, id, codec)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || row.ID.Valid {
				return row, err
			}
		}
		if errors.Is(listErr, io.EOF) {
			return organizationLogRow{}, nil
		}
		if listErr != nil {
			return organizationLogRow{}, listErr
		}
	}
}

func readArchivedLog(ctx context.Context, root *os.Root, path string, organizationID int64, id pgtype.UUID, codec *archiveZstd) (organizationLogRow, error) {
	if err := ctx.Err(); err != nil {
		return organizationLogRow{}, err
	}
	input, err := root.Open(path)
	if err != nil {
		return organizationLogRow{}, err
	}
	defer input.Close()
	info, err := input.Stat()
	if err != nil {
		return organizationLogRow{}, err
	}
	if !info.Mode().IsRegular() {
		return organizationLogRow{}, errors.New("log archive entry is not a regular file")
	}
	file, err := parquet.OpenFile(input, info.Size(), parquet.SkipBloomFilters(true), parquet.SkipPageIndex(true), parquet.FileCompressionCodecs(codec))
	if err != nil {
		return organizationLogRow{}, err
	}
	for _, field := range archivedLogSchema.Fields() {
		if _, ok := file.Schema().Lookup(field.Name()); !ok {
			return organizationLogRow{}, fmt.Errorf("archive column %q is missing", field.Name())
		}
	}
	if _, err := parquet.Convert(archivedLogSchema, file.Schema()); err != nil {
		return organizationLogRow{}, err
	}
	reader := parquet.NewGenericReader[archivedParquetLog](file, archivedLogSchema)
	defer reader.Close()
	var rows [32]archivedParquetLog
	canonicalID := id.String()
	for {
		if err := ctx.Err(); err != nil {
			return organizationLogRow{}, err
		}
		n, err := reader.Read(rows[:])
		for _, stored := range rows[:n] {
			if stored.OrganizationID == organizationID && stored.ID == canonicalID {
				return stored.logRow(id)
			}
		}
		if errors.Is(err, io.EOF) {
			return organizationLogRow{}, nil
		}
		if err != nil {
			return organizationLogRow{}, err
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
