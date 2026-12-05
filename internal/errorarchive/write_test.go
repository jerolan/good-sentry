package errorarchive

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/parquet-go/parquet-go"
)

func TestWriteEventPreservesArchiveIdentity(t *testing.T) {
	directory := t.TempDir()
	sdkID := "096fe8a5afde4500aaeb186dc19e9941"
	event := Event{
		ID: "01a21293-b67d-7266-928b-84b80312c7ca", EventID: &sdkID,
		Timestamp: time.Date(2026, 11, 25, 12, 0, 0, 125000000, time.UTC),
		IssueID:   2, OrganizationID: 1, Type: 1, Level: 3, Title: "Synthetic error",
		Data: `{"exception":{"values":[{"value":"Synthetic error"}]}}`,
		Tags: `{"environment":"test"}`, Hashes: `[]`,
	}
	path, err := WriteEvent(directory, event)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join("cold_storage", "issue_events_issueevent", "org_1", "20261125.parquet"); path != want {
		t.Fatalf("archive path %q, want %q", path, want)
	}
	fullPath := filepath.Join(directory, path)
	rows, err := parquet.ReadFile[Event](fullPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != event.ID || rows[0].EventID == nil ||
		*rows[0].EventID != "096fe8a5-afde-4500-aaeb-186dc19e9941" ||
		!rows[0].Timestamp.Equal(event.Timestamp) || rows[0].IssueID != event.IssueID ||
		rows[0].Data != event.Data || rows[0].Tags != event.Tags {
		t.Fatalf("unexpected archive rows: %+v", rows)
	}

	before, err := os.ReadFile(fullPath)
	if err != nil {
		t.Fatal(err)
	}
	event.Title = "Replacement event"
	if _, err := WriteEvent(directory, event); !errors.Is(err, os.ErrExist) {
		t.Fatalf("writing the same day returned %v, want file exists", err)
	}
	after, err := os.ReadFile(fullPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("existing archive changed")
	}
}
