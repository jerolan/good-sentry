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

func TestLargeSpanDay(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	day := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	raw, summary := "raw/20261211", "summary/20261211"
	for _, path := range []string{raw, summary} {
		if err := root.MkdirAll(path, 0755); err != nil {
			t.Fatal(err)
		}
	}
	hours := []time.Time{day, day.Add(time.Hour)}
	const perHour = 50001
	for _, hour := range hours {
		name := hour.Format("15") + ".parquet"
		rows := make([]spanFileRow, perHour)
		for i := range rows {
			rows[i] = spanFileRow{OrganizationID: 4, ProjectID: 5, Transaction: "checkout", Timestamp: hour.UnixMicro() + int64(i), Duration: 8}
		}
		if err := writeSpanFile(root, raw, filepath.Join(raw, name), rows); err != nil {
			t.Fatal(err)
		}
		totals := newHourSummary()
		for _, row := range rows {
			if err := totals.add(row); err != nil {
				t.Fatal(err)
			}
		}
		if err := writeSpanFile(root, summary, filepath.Join(summary, name), totals.rows(hour)); err != nil {
			t.Fatal(err)
		}
	}
	compact := func() error {
		archive := logArchive{root: dir, slots: make(chan struct{}, 1)}
		return archive.read(context.Background(), func(reader archiveReader) error {
			return reader.compactDay(4, day, hours, raw, summary, false, false)
		})
	}
	// Corrupt the final summary after several raw batches have been staged.
	last := filepath.Join(summary, "01.parquet")
	if err := root.Rename(last, last+".saved"); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(last, []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := compact(); err == nil {
		t.Fatal("accepted truncated summary")
	}
	for _, folder := range []string{"raw", "summary"} {
		files, err := os.ReadDir(filepath.Join(dir, folder))
		if err != nil || len(files) != 1 || !files[0].IsDir() {
			t.Fatal("partial output or leaked temporary file", files, err)
		}
	}
	if err := root.Rename(last+".saved", last); err != nil {
		t.Fatal(err)
	}
	if err := compact(); err != nil {
		t.Fatal(err)
	}
	rows, err := parquet.ReadFile[spanFileRow](filepath.Join(dir, raw+".parquet"))
	if err != nil || len(rows) != 2*perHour {
		t.Fatal(len(rows), err)
	}
	for i, row := range rows {
		if row.Timestamp != hours[i/perHour].UnixMicro()+int64(i%perHour) {
			t.Fatal("unexpected span at", i)
		}
	}
	totals, err := parquet.ReadFile[hourlySpan](filepath.Join(dir, summary+".parquet"))
	if err != nil || len(totals) != 2 || totals[0].Count != perHour || totals[1].Count != perHour {
		t.Fatal(totals, err)
	}
}

func TestLargeMixedSpanDay(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	day := time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)
	raw := filepath.Join("cold_storage", "performance_spans", "org_4", "20261211")
	if err := root.MkdirAll(raw, 0755); err != nil {
		t.Fatal(err)
	}
	rows := make([]spanFileRow, 100001)
	for i := range rows {
		rows[i] = spanFileRow{OrganizationID: 4, ProjectID: 5, Transaction: "checkout", TransactionID: "task", SpanID: strconv.Itoa(i), Timestamp: day.UnixMicro() + int64(i), Duration: 2}
	}
	legacy := filepath.Join(raw, "chunk_older.parquet")
	if err := writeSpanFile(root, raw, legacy, rows); err != nil {
		t.Fatal(err)
	}
	extra := rows[0]
	extra.SpanID = "distinct"
	extra.Timestamp = day.Add(time.Hour).UnixMicro()
	if _, err := publishSpanChunk(root, []pendingSpan{{ID: uuid.New(), Row: extra}}); err != nil {
		t.Fatal(err)
	}
	conflict := filepath.Join(raw, "chunk_overlap.parquet")
	if err := writeSpanFile(root, raw, conflict, []spanFileRow{extra}); err != nil {
		t.Fatal(err)
	}
	compact := func() error { return compactSpanHours(context.Background(), dir, day.Add(25*time.Hour)) }
	if err := compact(); err == nil {
		t.Fatal("accepted overlap with hourly span")
	}
	for _, path := range []string{raw + ".parquet", filepath.Join("cold_storage", "performance_spans_rollup", "org_4", "20261211.parquet")} {
		if _, err := root.Stat(path); !os.IsNotExist(err) {
			t.Fatal(path, err)
		}
	}
	if err := root.Remove(conflict); err != nil {
		t.Fatal(err)
	}
	if err := compact(); err != nil {
		t.Fatal(err)
	}
	got, err := parquet.ReadFile[spanFileRow](filepath.Join(dir, raw+".parquet"))
	if err != nil || len(got) != len(rows)+1 || got[len(rows)] != extra {
		t.Fatal(len(got), err)
	}
	if _, err := root.Stat(legacy); err != nil {
		t.Fatal(err)
	}
}
