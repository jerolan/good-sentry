package portal

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/parquet-go/parquet-go"
)

func TestSpanRollupSealsOnce(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	hour := time.Date(2026, 12, 11, 16, 0, 0, 0, time.UTC)
	summary := filepath.Join(dir, "cold_storage", "performance_spans_rollup", "org_4", "20261211", "16.parquet")
	ctx := context.Background()
	for i, duration := range []float64{1, 3, 8} {
		item := pendingSpan{ID: uuid.New(), Row: spanFileRow{OrganizationID: 4, ProjectID: 5, Transaction: "checkout", TransactionID: []string{"a", "a", "b"}[i], SpanID: uuid.NewString(), Op: "render", Description: "checkout", Duration: duration, Timestamp: hour.UnixMicro()}}
		if n, err := publishSpanChunk(root, []pendingSpan{item}); err != nil || n != 1 {
			t.Fatalf("publish %d: %v", n, err)
		}
	}
	if err := compactSpanHours(ctx, dir, hour.Add(79*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(summary); !os.IsNotExist(err) {
		t.Fatal("open hour has a summary")
	}
	for i := 0; i < 3; i++ {
		if i == 1 {
			if err := os.Remove(summary); err != nil {
				t.Fatal(err)
			}
		}
		if err := compactSpanHours(ctx, dir, hour.Add(81*time.Minute)); err != nil {
			t.Fatal(err)
		}
		rows, err := parquet.ReadFile[hourlySpan](summary)
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows=%+v err=%v", rows, err)
		}
		row := rows[0]
		if row.Count != 3 || row.Transactions != 2 || row.P50 != 3 || row.P95 != 8 || row.Minimum != 1 || row.Maximum != 8 || row.Duration != 12 || row.Hour != hour.UnixMicro() {
			t.Fatalf("summary=%+v", row)
		}
	}
}
