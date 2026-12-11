package portal

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/parquet-go/parquet-go"
)

type archivedIssueEvent struct {
	ID             string    `parquet:"id"`
	EventID        *string   `parquet:"event_id,optional"`
	Timestamp      time.Time `parquet:"timestamp"`
	IssueID        int64     `parquet:"issue_id"`
	OrganizationID int64     `parquet:"organization_id"`
	ReleaseID      *int64    `parquet:"release_id,optional"`
	Type           int16     `parquet:"type"`
	Level          int16     `parquet:"level"`
	Title          string    `parquet:"title"`
	Transaction    *string   `parquet:"transaction,optional"`
	Hashes         string    `parquet:"hashes"`
	Data           string    `parquet:"data"`
	Tags           string    `parquet:"tags"`
}

var archivedIssueSchema = parquet.SchemaOf(archivedIssueEvent{})

// archivedOccurrence is called after confirming access to the active issue.
// An empty ID is the latest-occurrence fallback, used only when no hot rows remain.
func (p *portal) archivedOccurrence(ctx context.Context, project project, issueID int64, requested string) (event, error) {
	selected, err := p.findArchivedIssueEvent(ctx, project.OrganizationID, issueID, requested)
	if err != nil {
		return event{}, err
	}

	serverID := strings.ReplaceAll(selected.ID, "-", "")
	item := event{ArchivedID: serverID, ID: serverID, Message: selected.Title, ReceivedAt: selected.Timestamp.UTC()}
	if selected.EventID != nil {
		item.ID = strings.ReplaceAll(*selected.EventID, "-", "")
	}
	item = decodeGlitchTipV7Event(item, json.RawMessage(selected.Data), json.RawMessage(selected.Tags))
	if item.Environment == "" {
		item.Environment = item.Tags["environment"]
	}
	item.Release = item.Tags["release"]
	if selected.ReleaseID != nil {
		err := p.db.QueryRow(ctx, `
			SELECT r.version, EXISTS (SELECT 1 FROM releases_release_projects WHERE release_id = r.id AND project_id = $3)
			FROM releases_release r WHERE r.id = $1 AND r.organization_id = $2
		`, *selected.ReleaseID, project.OrganizationID, project.ID).Scan(&item.Release, &item.ReleaseLink)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return event{}, err
		}
	}
	return item, nil
}

func (p *portal) findArchivedIssueEvent(ctx context.Context, organizationID, issueID int64, requested string) (archivedIssueEvent, error) {
	if p.logArchive == nil || organizationID <= 0 || (requested == "" && issueID <= 0) {
		return archivedIssueEvent{}, pgx.ErrNoRows
	}

	var start, end time.Time
	if requested == "" {
		var lastSeen time.Time
		err := p.db.QueryRow(ctx, `
			SELECT last_seen FROM issue_events_issueindex WHERE issue_id = $1 AND organization_id = $2
		`, issueID, organizationID).Scan(&lastSeen)
		if err != nil {
			return archivedIssueEvent{}, err
		}
		start, end = lastSeen.AddDate(0, 0, -1), lastSeen.AddDate(0, 0, 1)
	} else {
		id, err := uuid.Parse(requested)
		if err != nil || id.Version() != 7 {
			return archivedIssueEvent{}, pgx.ErrNoRows
		}
		start = archiveIssueTime(id)
		end = start.Add(time.Millisecond)
		requested = id.String()
	}

	prefix := filepath.Join("cold_storage", "issue_events_issueevent", "org_"+strconv.FormatInt(organizationID, 10))
	var selected archivedIssueEvent
	err := p.logArchive.read(ctx, func(reader archiveReader) error {
		start, end = start.UTC(), end.UTC()
		day := time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
		for !day.AddDate(0, 0, 1).Before(start) {
			err := readArchiveDay(reader, filepath.Join(prefix, day.Format("20060102")), archivedIssueSchema,
				func(row archivedIssueEvent) (bool, error) {
					if row.OrganizationID != organizationID || (issueID > 0 && row.IssueID != issueID) ||
						(requested != "" && row.ID != requested) || row.ID <= selected.ID {
						return false, nil
					}
					id, err := uuid.Parse(row.ID)
					if err != nil || id.Version() != 7 {
						return false, nil
					}
					received := archiveIssueTime(id)
					if received.Before(start) || !received.Before(end) {
						return false, nil
					}
					selected = row
					return requested != "", nil
				})
			if err != nil || selected.ID != "" {
				return err
			}
			day = day.AddDate(0, 0, -1)
		}
		return nil
	})
	if errors.Is(err, os.ErrNotExist) || (err == nil && selected.ID == "") {
		return archivedIssueEvent{}, pgx.ErrNoRows
	}
	if err != nil {
		return archivedIssueEvent{}, err
	}

	return selected, nil
}

func archiveIssueTime(id uuid.UUID) time.Time {
	return time.UnixMilli(int64(binary.BigEndian.Uint64(id[:8]) >> 16)).UTC()
}
