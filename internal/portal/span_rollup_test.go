package portal

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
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

func TestLargeSpanHour(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	hour := time.Date(2026, 12, 11, 16, 0, 0, 0, time.UTC)
	path := filepath.Join("cold_storage", "performance_spans", "org_4", "20261211", "16")
	if err := root.MkdirAll(path, 0755); err != nil {
		t.Fatal(err)
	}
	const size = 50001
	for i, name := range []string{"chunk_a.parquet", "chunk_b.parquet"} {
		rows := make([]spanFileRow, size)
		for j := range rows {
			rows[j] = spanFileRow{OrganizationID: 4, ProjectID: 5, Transaction: "checkout", Op: "render", TransactionID: strconv.Itoa(j), SpanID: strconv.Itoa(j + i*size), Timestamp: hour.UnixMicro() + int64(j+i*size), Duration: float64(1 + j + i*size)}
		}
		if err := writeSpanFile(root, path, filepath.Join(path, name), rows); err != nil {
			t.Fatal(err)
		}
	}
	if err := compactSpanHours(context.Background(), dir, hour.Add(81*time.Minute)); err != nil {
		t.Fatal(err)
	}
	totals, err := parquet.ReadFile[hourlySpan](filepath.Join(dir, "cold_storage", "performance_spans_rollup", "org_4", "20261211", "16.parquet"))
	if err != nil || len(totals) != 1 {
		t.Fatal(totals, err)
	}
	got := totals[0]
	if got.Count != 100002 || got.Transactions != 50001 || got.P50 != 50001 || got.P95 != 95002 || got.Minimum != 1 || got.Maximum != 100002 || got.Duration != 5000250003 {
		t.Fatalf("unexpected summary %+v", got)
	}
	rows, err := parquet.ReadFile[spanFileRow](filepath.Join(dir, path+".parquet"))
	if err != nil || len(rows) != 100002 {
		t.Fatal(len(rows), err)
	}
}

func TestHourSummaryBudget(t *testing.T) {
	h := newHourSummary()
	row := spanFileRow{TransactionID: "first", Description: "checkout"}
	if err := h.add(row); err != nil {
		t.Fatal(err)
	}
	h.remaining = 32
	row.TransactionID = "second"
	if h.add(row) == nil {
		t.Fatal("accepted another distinct transaction")
	}
	row.TransactionID = "first"
	if err := h.add(row); err != nil {
		t.Fatal(err)
	}
	totals := h.rows(time.Time{})
	if len(totals) != 1 || totals[0].Count != 2 || totals[0].Transactions != 1 {
		t.Fatal(totals)
	}
}
