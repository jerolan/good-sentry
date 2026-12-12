// Package errorarchive writes errors in the event archive's Parquet format.
package errorarchive

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/parquet-go/parquet-go"
	parquetzstd "github.com/parquet-go/parquet-go/compress/zstd"
)

const (
	// MaxEvents and MaxJSONBytes bound the entire daily archive write.
	MaxEvents    = 16
	MaxJSONBytes = 1 << 20
)

type Event struct {
	ID             string    `json:"id" parquet:"id"`
	EventID        *string   `json:"event_id" parquet:"event_id,optional"`
	Timestamp      time.Time `json:"timestamp" parquet:"timestamp,timestamp(microsecond:local)"`
	IssueID        int64     `json:"issue_id" parquet:"issue_id"`
	OrganizationID int64     `json:"organization_id" parquet:"organization_id"`
	ReleaseID      *int64    `json:"release_id" parquet:"release_id,optional"`
	Type           int16     `json:"type" parquet:"type"`
	Level          int16     `json:"level" parquet:"level"`
	Title          string    `json:"title" parquet:"title"`
	Transaction    string    `json:"transaction" parquet:"transaction"`
	Data           string    `json:"data" parquet:"data"`
	Tags           string    `json:"tags" parquet:"tags"`
	Hashes         string    `json:"hashes" parquet:"hashes"`
}

// WriteEvent publishes an archive with one occurrence.
func WriteEvent(directory string, event Event) (string, error) {
	return WriteEvents(directory, []Event{event})
}

// WriteEvents publishes one bounded daily archive under an existing local
// root. All occurrences must share an organization and UTC receipt day.
func WriteEvents(directory string, events []Event) (string, error) {
	if len(events) == 0 || len(events) > MaxEvents {
		return "", fmt.Errorf("an archive requires between 1 and %d events", MaxEvents)
	}
	ordered := make([]Event, len(events))
	var day string
	var jsonBytes int
	for i, event := range events {
		jsonBytes += len(event.Data) + len(event.Tags) + len(event.Hashes)
		if jsonBytes > MaxJSONBytes || len(event.Title) > 4096 || len(event.Transaction) > 4096 {
			return "", errors.New("events exceed the bounded archive payload")
		}
		row, receiptDay, err := normalizeEvent(event)
		if err != nil {
			return "", err
		}
		if i == 0 {
			day = receiptDay
		}
		if receiptDay != day || row.OrganizationID != events[0].OrganizationID {
			return "", errors.New("events must share one organization and UTC receipt day")
		}
		ordered[i] = row
	}
	slices.SortFunc(ordered, func(a, b Event) int { return strings.Compare(b.ID, a.ID) })
	for i := 1; i < len(ordered); i++ {
		if ordered[i].ID == ordered[i-1].ID {
			return "", errors.New("duplicate server event identifier")
		}
	}

	organization := filepath.Join("cold_storage", "issue_events_issueevent", "org_"+strconv.FormatInt(ordered[0].OrganizationID, 10))
	path := filepath.Join(organization, day+".parquet")
	root, err := os.OpenRoot(directory)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := root.MkdirAll(organization, 0o755); err != nil {
		return "", err
	}
	// Readers prefer a daily file to chunks for the same day.
	if _, err := root.Lstat(filepath.Join(organization, day)); err == nil {
		return "", errors.New("archive day already has a chunk directory")
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	suffix, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	pending := filepath.Join(organization, "."+day+"-"+suffix.String()+".tmp")
	file, err := root.OpenFile(pending, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	defer root.Remove(pending)
	defer file.Close()

	writer := parquet.NewGenericWriter[Event](file, parquet.Compression(&parquetzstd.Codec{Concurrency: 1}))
	_, writeErr := writer.Write(ordered)
	if err := errors.Join(writeErr, writer.Close()); err != nil {
		return "", err
	}
	if err := file.Sync(); err != nil {
		return "", err
	}
	if err := file.Close(); err != nil {
		return "", err
	}
	// Publication uses the same filesystem and fails if another file exists.
	if err := root.Link(pending, path); err != nil {
		return "", fmt.Errorf("publish archive without replacing an existing file: %w", err)
	}
	return path, nil
}

func normalizeEvent(event Event) (Event, string, error) {
	id, err := uuid.Parse(event.ID)
	if err != nil || id.Version() != 7 || event.IssueID <= 0 || event.OrganizationID <= 0 ||
		event.Type != 1 || event.Timestamp.IsZero() || (event.ReleaseID != nil && *event.ReleaseID <= 0) {
		return Event{}, "", errors.New("archive requires an error with valid server and database identifiers")
	}
	event.ID = id.String()
	if event.EventID != nil {
		clientID, err := uuid.Parse(*event.EventID)
		if err != nil || clientID == uuid.Nil {
			return Event{}, "", errors.New("invalid SDK event identifier")
		}
		canonical := clientID.String()
		event.EventID = &canonical
	}
	if !jsonContainer(event.Data, "{") || !jsonContainer(event.Tags, "{") || !jsonContainer(event.Hashes, "[") {
		return Event{}, "", errors.New("event archive requires JSON objects for data and tags, and an array for hashes")
	}
	event.Timestamp = event.Timestamp.UTC()
	day := time.UnixMilli(int64(binary.BigEndian.Uint64(id[:8]) >> 16)).UTC().Format("20060102")
	return event, day, nil
}

func jsonContainer(value, opener string) bool {
	return strings.HasPrefix(strings.TrimSpace(value), opener) && json.Valid([]byte(value))
}
