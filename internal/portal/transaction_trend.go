package portal

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"
	"time"

	"github.com/parquet-go/parquet-go"
)

type spanSummary struct {
	Name         string  `parquet:"transaction_name"`
	Hour         int64   `parquet:"hour_bucket,timestamp(microsecond)"`
	Count        int64   `parquet:"count"`
	Transactions int64   `parquet:"transaction_count"`
	Duration     float64 `parquet:"sum_duration"`
}

type dailyTransaction struct {
	Date         string  `json:"date"`
	Count        int64   `json:"count"`
	Transactions int64   `json:"transactionCount"`
	Average      float64 `json:"avgDuration"`
	Total        float64 `json:"totalTime"`
}

var summarySchema = parquet.SchemaOf(spanSummary{})

func (archive *logArchive) transactionTrend(ctx context.Context, org int64, name string, start, end time.Time) ([]dailyTransaction, error) {
	rows := []dailyTransaction{}
	if archive == nil || org == 0 || !start.Before(end) {
		return rows, nil
	}
	base := filepath.Join("cold_storage", "performance_spans_rollup", "org_"+strconv.FormatInt(org, 10))
	from, to := start.UnixMicro(), end.UnixMicro()
	err := archive.read(ctx, func(reader archiveReader) error {
		return reader.visitPerformanceDays(base, start, end, func(path string, day time.Time) error {
			item := dailyTransaction{Date: day.Format("2006-01-02T15:04:05")}
			err := readArchiveDay(reader, path, summarySchema, func(row spanSummary) (bool, error) {
				if row.Name == name && row.Hour >= from && row.Hour < to {
					item.Count += row.Count
					item.Transactions += row.Transactions
					item.Total += row.Duration
				}
				return false, nil
			})
			if err != nil {
				return err
			}
			if item.Count > 0 {
				item.Average = item.Total / float64(item.Count)
				rows = append(rows, item)
			}
			return nil
		})
	})
	if errors.Is(err, fs.ErrNotExist) {
		return []dailyTransaction{}, nil
	}
	return rows, err
}
