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

func TestSpanChunkRecovery(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	stamp := time.Date(2026, 12, 13, 5, 0, 0, 0, time.UTC)
	first := pendingSpan{ID: uuid.New(), Row: spanFileRow{OrganizationID: 5, ProjectID: 7, Transaction: "checkout", SpanID: "0000000000000001", TransactionID: "00000000000000000000000000000001", Op: "cache.get", Duration: 12, Timestamp: stamp.UnixMicro()}}
	second := first
	second.ID = uuid.New()
	second.Row.SpanID = "0000000000000002"
	items := []pendingSpan{first, second}
	if n, err := publishSpanChunk(root, items); err != nil || n != 2 {
		t.Fatalf("initial publication: %d %v", n, err)
	}
	extra := second
	extra.ID = uuid.New()
	extra.Row.SpanID = "0000000000000003"
	items = append(items, extra)
	if n, err := publishSpanChunk(root, items); err != nil || n != 2 {
		t.Fatalf("recover committed file with pending rows: %d %v", n, err)
	}
	if n, err := publishSpanChunk(root, items[2:]); err != nil || n != 1 {
		t.Fatalf("publish next eligible record: %d %v", n, err)
	}
	archive := &logArchive{root: dir, slots: make(chan struct{}, 1)}
	groups, err := archive.transactionSpans(context.Background(), 5, "checkout", stamp, stamp.Add(time.Hour))
	if err != nil || len(groups) != 1 || groups[0].Count != 3 || groups[0].Total != 36 {
		t.Fatalf("got %+v %v", groups, err)
	}
	changed := first
	changed.Row.Duration = 40
	if n, err := publishSpanChunk(root, []pendingSpan{changed}); err == nil || n != 0 {
		t.Fatal("conflict must preserve pending data")
	}
	sealed := filepath.Join(dir, "cold_storage", "performance_spans", "org_5", "20261213", "05.parquet")
	if err := os.WriteFile(sealed, []byte("sealed"), 0600); err != nil {
		t.Fatal(err)
	}
	if n, err := publishSpanChunk(root, []pendingSpan{second}); err == nil || n != 0 {
		t.Fatal("unreadable sealed file must preserve pending data")
	}
}

func TestLateSpanLeavesSealedPeriodVisible(t *testing.T) {
	for _, period := range []string{"20261213", "20261213/05"} {
		t.Run(period, func(t *testing.T) {
			dir := t.TempDir()
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			stamp := time.Date(2026, 12, 13, 5, 0, 0, 0, time.UTC)
			path := filepath.Join(dir, "cold_storage", "performance_spans", "org_5", period+".parquet")
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			row := spanFileRow{OrganizationID: 5, ProjectID: 7, Transaction: "checkout", SpanID: "0000000000000001", TransactionID: "00000000000000000000000000000001", Op: "cache.get", Duration: 12, Timestamp: stamp.UnixMicro()}
			if err := parquet.WriteFile(path, []spanFileRow{row}); err != nil {
				t.Fatal(err)
			}
			late := pendingSpan{ID: uuid.New(), Row: row}
			late.Row.SpanID = "0000000000000002"
			late.Row.Duration = 25
			for range 2 {
				if n, err := publishSpanChunk(root, []pendingSpan{late}); err != nil || n != 1 {
					t.Fatalf("late publication: %d %v", n, err)
				}
			}
			archive := &logArchive{root: dir, slots: make(chan struct{}, 1)}
			groups, err := archive.transactionSpans(context.Background(), 5, "checkout", stamp, stamp.Add(time.Hour))
			if err != nil || len(groups) != 1 || groups[0].Count != 1 || groups[0].Total != 12 {
				t.Fatalf("sealed results changed: %+v %v", groups, err)
			}
		})
	}
}
