package portal

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"
)

func TestRepeatedSpanThresholdBeforeRounding(t *testing.T) {
	root := t.TempDir()
	archive := &logArchive{root: root, slots: make(chan struct{}, 1)}
	base := filepath.Join(root, "cold_storage", "performance_spans", "org_5")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	row := archivedSpan{OrganizationID: 5, Name: "checkout", ProjectID: 2, Op: "db.query", Description: "products", Timestamp: day.UnixMicro(), Duration: 2}
	var rows []archivedSpan
	for i := 0; i < 16; i++ {
		row.TransactionID = []string{"one", "two", "three"}[i%3]
		rows = append(rows, row)
	}
	if err := parquet.WriteFile(filepath.Join(base, "20261212.parquet"), rows); err != nil {
		t.Fatal(err)
	}
	q := spanGroupQuery{prefix: "db", limit: 10}
	groups, err := archive.repeatedSpans(context.Background(), 5, day, day.AddDate(0, 0, 1), q, 5.31)
	if err != nil || len(groups) != 1 || groups[0].Ratio != 5.3 || groups[0].Transactions != 3 || groups[0].Total != 32 {
		t.Fatalf("groups=%+v err=%v", groups, err)
	}
	groups, err = archive.repeatedSpans(context.Background(), 5, day, day.AddDate(0, 0, 1), q, 16.0/3)
	if err != nil || len(groups) != 0 {
		t.Fatalf("equal threshold=%+v err=%v", groups, err)
	}
}
