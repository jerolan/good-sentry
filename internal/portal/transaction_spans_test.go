package portal

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"
)

func TestTransactionSpanArchive(t *testing.T) {
	root := t.TempDir()
	archive := &logArchive{root: root, slots: make(chan struct{}, 1)}
	start := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	path := filepath.Join(root, "cold_storage", "performance_spans", "org_7", "20261213", "12")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	row := archivedSpan{OrganizationID: 7, Name: "order", Op: "render", Description: "checkout", Timestamp: start.UnixMicro()}
	var rows []archivedSpan
	for ms := 1; ms <= 20; ms++ {
		row.Duration = float64(ms)
		rows = append(rows, row)
	}
	other := row
	other.Timestamp = end.UnixMicro()
	rows = append(rows, other)
	other = row
	other.Name = "inventory"
	rows = append(rows, other)
	other = row
	other.OrganizationID = 9
	rows = append(rows, other)
	other = row
	other.Description = "receipt"
	rows = append(rows, other)
	if err := parquet.WriteFile(filepath.Join(path, "chunk_1.parquet"), rows); err != nil {
		t.Fatal(err)
	}
	for _, compact := range []bool{false, true} {
		if compact {
			if err := parquet.WriteFile(path+".parquet", rows); err != nil {
				t.Fatal(err)
			}
		}
		result, err := archive.transactionSpans(context.Background(), 7, "order", start, end)
		if err != nil || len(result) != 2 || result[0].Count != 20 || result[0].Average != 10.5 || result[0].P95 != 19 || result[0].Total != 210 || result[1].Description != "receipt" {
			t.Fatalf("compacted=%v groups=%+v err=%v", compact, result, err)
		}
	}
}

func TestOrganizationSpanGrouping(t *testing.T) {
	root := t.TempDir()
	archive := &logArchive{root: root, slots: make(chan struct{}, 1)}
	base := filepath.Join(root, "cold_storage", "performance_spans", "org_5")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	row := archivedSpan{OrganizationID: 5, Name: "checkout", ProjectID: 2, Op: "cache.get", Description: "products", Timestamp: day.UnixMicro(), Duration: 9}
	rows := []archivedSpan{row}
	row.ProjectID = 3
	row.Name = "inventory"
	row.Duration = 3
	rows = append(rows, row)
	row.Description = "accounts"
	row.Duration = 11
	rows = append(rows, row)
	if err := parquet.WriteFile(filepath.Join(base, "20261212.parquet"), rows); err != nil {
		t.Fatal(err)
	}
	query := spanGroupQuery{prefix: "cache", order: "-count", limit: 2}
	groups, err := archive.spanGroups(context.Background(), 5, day, day.AddDate(0, 0, 1), query)
	if err != nil || len(groups) != 2 || groups[0].Count != 2 || groups[0].Average != 6 || groups[0].P95 != 9 {
		t.Fatalf("groups=%+v err=%v", groups, err)
	}
	query.projects = []int64{3}
	query.order = "avg_duration"
	query.limit = 1
	groups, err = archive.spanGroups(context.Background(), 5, day, day.AddDate(0, 0, 1), query)
	if err != nil || len(groups) != 1 || groups[0].Average != 3 || groups[0].Description != "products" {
		t.Fatalf("filtered=%+v err=%v", groups, err)
	}
}
