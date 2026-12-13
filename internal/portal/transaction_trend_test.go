package portal

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"
)

func TestTransactionTrend(t *testing.T) {
	root := t.TempDir()
	archive := &logArchive{root: root, slots: make(chan struct{}, 1)}
	start := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	base := filepath.Join(root, "cold_storage", "performance_spans_rollup", "org_4")
	day := filepath.Join(base, "20261212")
	if err := os.MkdirAll(day, 0700); err != nil {
		t.Fatal(err)
	}
	values := []spanSummary{
		{Name: "queue", Count: 2, Transactions: 1, Duration: 6, Hour: start.UnixMicro()},
		{Name: "queue", Count: 1, Transactions: 1, Duration: 9, Hour: start.Add(time.Hour).UnixMicro()},
		{Name: "other", Count: 4, Transactions: 4, Duration: 8, Hour: start.UnixMicro()},
	}
	for _, path := range []string{day + ".parquet", filepath.Join(day, "12.parquet")} {
		if err := parquet.WriteFile(path, values); err != nil {
			t.Fatal(err)
		}
	}
	day = filepath.Join(base, "20261213")
	if err := os.MkdirAll(day, 0700); err != nil {
		t.Fatal(err)
	}
	values[0].Hour = end.Add(-time.Hour).UnixMicro()
	values[1].Hour = end.UnixMicro()
	if err := parquet.WriteFile(filepath.Join(day, "11.parquet"), values); err != nil {
		t.Fatal(err)
	}
	rows, err := archive.transactionTrend(context.Background(), 4, "queue", start, end)
	if err != nil || len(rows) != 2 || rows[0].Count != 3 || rows[0].Transactions != 2 || rows[0].Average != 5 || rows[0].Total != 15 || rows[1].Count != 2 || rows[1].Total != 6 {
		t.Fatalf("trend=%+v error=%v", rows, err)
	}
}
