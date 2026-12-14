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

func TestSpanDay(t *testing.T) {
	for _, broken := range []bool{false, true} {
		dir := t.TempDir()
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		day := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
		raw := filepath.Join(dir, "cold_storage", "performance_spans", "org_4", "20261211")
		summary := filepath.Join(dir, "cold_storage", "performance_spans_rollup", "org_4", "20261211")
		for _, h := range []int{1, 18} {
			item := pendingSpan{ID: uuid.New(), Row: spanFileRow{OrganizationID: 4, ProjectID: 5, Transaction: "checkout", TransactionID: uuid.NewString(), SpanID: uuid.NewString(), Duration: float64(h), Timestamp: day.Add(time.Duration(h) * time.Hour).UnixMicro()}}
			if _, err := publishSpanChunk(root, []pendingSpan{item}); err != nil {
				t.Fatal(err)
			}
		}
		compact := func(minutes int) error {
			return compactSpanHours(context.Background(), dir, day.Add(24*time.Hour+time.Duration(minutes)*time.Minute))
		}
		absent := func() {
			t.Helper()
			for _, path := range []string{raw, summary} {
				if _, err := os.Stat(path + ".parquet"); !os.IsNotExist(err) {
					t.Fatal("unexpected daily file", path, err)
				}
			}
		}
		if err := compact(19); err != nil {
			t.Fatal(err)
		}
		absent()
		if broken {
			legacy := filepath.Join(raw, "chunk_older.parquet")
			if err := os.Link(filepath.Join(raw, "01.parquet"), legacy); err != nil {
				t.Fatal(err)
			}
			if err := compact(21); err == nil {
				t.Fatal("ignored an older day-level fragment")
			}
			absent()
			if err := os.Remove(legacy); err != nil {
				t.Fatal(err)
			}

			if err := os.WriteFile(filepath.Join(summary, "18.parquet"), []byte("truncated"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := compact(21); err == nil {
				t.Fatal("accepted broken summary")
			}
			absent()
			continue
		}
		for _, missing := range []string{"", raw, summary, ""} {
			if missing != "" {
				if err := os.Remove(missing + ".parquet"); err != nil {
					t.Fatal(err)
				}
			}
			if err := compact(21); err != nil {
				t.Fatal(err)
			}
			rows, err := parquet.ReadFile[spanFileRow](raw + ".parquet")
			if err != nil || len(rows) != 2 || rows[0].Duration != 1 || rows[1].Duration != 18 {
				t.Fatalf("raw %v %v", rows, err)
			}
			totals, err := parquet.ReadFile[hourlySpan](summary + ".parquet")
			if err != nil || len(totals) != 2 || totals[0].Count != 1 || totals[1].P95 != 18 || totals[1].Hour != rows[1].Timestamp {
				t.Fatalf("summary %v %v", totals, err)
			}
		}
	}
}

func TestHistoricalSpanFragments(t *testing.T) {
	for _, mixed := range []bool{false, true} {
		dir := t.TempDir()
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		day := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
		path := filepath.Join("cold_storage", "performance_spans", "org_4", "20261211")
		if err := root.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
		chunk := filepath.Join(path, "chunk_previous.parquet")
		row := spanFileRow{OrganizationID: 4, ProjectID: 5, Transaction: "checkout", TransactionID: uuid.NewString(), SpanID: uuid.NewString(), Duration: 9, Timestamp: day.Add(time.Hour).UnixMicro()}
		if err := writeSpanFile(root, path, chunk, []spanFileRow{row}); err != nil {
			t.Fatal(err)
		}
		want := 1
		if mixed {
			row.SpanID = uuid.NewString()
			row.Timestamp = day.Add(2 * time.Hour).UnixMicro()
			if _, err := publishSpanChunk(root, []pendingSpan{{ID: uuid.New(), Row: row}}); err != nil {
				t.Fatal(err)
			}
			want++
		}
		archive := logArchive{root: dir, slots: make(chan struct{}, 1)}
		ctx := context.Background()
		for pass := 0; pass < 3; pass++ {
			if pass > 0 {
				if err := compactSpanHours(ctx, dir, day.Add(25*time.Hour)); err != nil {
					t.Fatal(err)
				}
			}
			count := 0
			err := archive.read(ctx, func(reader archiveReader) error {
				return reader.visitSpans(4, day, day.Add(24*time.Hour), func(span archivedSpan) error { count++; return nil })
			})
			if err != nil || count != want {
				t.Fatalf("pass %d mixed %v count %d: %v", pass, mixed, count, err)
			}
		}
		if _, err := root.Stat(chunk); err != nil {
			t.Fatal(err)
		}
		rows, err := parquet.ReadFile[spanFileRow](filepath.Join(dir, path+".parquet"))
		if err != nil || len(rows) != want {
			t.Fatal(rows, err)
		}
		totals, err := parquet.ReadFile[hourlySpan](filepath.Join(dir, "cold_storage", "performance_spans_rollup", "org_4", "20261211.parquet"))
		if mixed && (err != nil || len(totals) != 1 || totals[0].Count != 1) {
			t.Fatal(totals, err)
		}
		if !mixed && !os.IsNotExist(err) {
			t.Fatal("unexpected historical summary", err)
		}
	}
}
