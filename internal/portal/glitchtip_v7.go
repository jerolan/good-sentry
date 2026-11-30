package portal

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type glitchTipV7Store struct {
	db            *pgxpool.Pool
	operatorEmail string
}

const (
	glitchTipV7Message = 0
	glitchTipV7Error   = 1
	glitchTipV7CSP     = 2
)

// CheckGlitchTipV7Schema verifies the pinned persistence contract without mutating it.
func CheckGlitchTipV7Schema(ctx context.Context, db *pgxpool.Pool) error {
	var ready bool
	err := db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM django_migrations WHERE app = 'issue_events' AND name = '0022_drop_issue_hot_columns'
		) AND EXISTS (
			SELECT 1 FROM django_migrations WHERE app = 'projects' AND name = '0023_project_scrub_config'
		) AND to_regclass('issue_events_issueevent') IS NOT NULL
		  AND to_regclass('issue_events_issueindex') IS NOT NULL
		  AND to_regclass('issue_events_issuehash') IS NOT NULL
		  AND to_regclass('issue_events_userreport') IS NOT NULL
		  AND to_regclass('projects_projectkey') IS NOT NULL
		  AND to_regclass('projects_projectcounter') IS NOT NULL
		  AND to_regclass('teams_team_projects') IS NOT NULL
		  AND to_regclass('environments_environmentproject') IS NOT NULL
		  AND to_regclass('issue_events_tagkey') IS NOT NULL
		  AND to_regclass('issue_events_tagvalue') IS NOT NULL
		  AND to_regclass('issue_events_issuetag') IS NOT NULL
		  AND to_regclass('mfa_authenticator') IS NOT NULL`).Scan(&ready)
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("missing GlitchTip v7.0.0 migrations or relations")
	}
	return nil
}

func (s *glitchTipV7Store) projects(ctx context.Context) ([]project, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.name FROM projects_project p
		JOIN organizations_ext_organization o ON o.id = p.organization_id
		WHERE NOT p.is_deleted AND NOT o.is_deleted AND ($1::bigint = 0 OR EXISTS (
			SELECT 1 FROM organizations_ext_organizationuser m
			WHERE m.organization_id = o.id AND m.user_id = $1
		)) ORDER BY p.id`, currentAccountID(ctx))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (project, error) {
		var item project
		err := row.Scan(&item.ID, &item.Name)
		return item, err
	})
}

func (s *glitchTipV7Store) project(ctx context.Context, projectID int64) (project, error) {
	item := project{ID: projectID}
	err := s.db.QueryRow(ctx, `
		SELECT p.name, o.name, p.slug, COALESCE(p.platform, ''), COALESCE((
			SELECT string_agg(t.slug, ', ' ORDER BY t.slug) FROM teams_team_projects pt
			JOIN teams_team t ON t.id = pt.team_id WHERE pt.project_id = p.id
		), '')
		FROM projects_project p
		JOIN organizations_ext_organization o ON o.id = p.organization_id
		WHERE p.id = $1 AND NOT p.is_deleted AND NOT o.is_deleted AND ($2::bigint = 0 OR EXISTS (
			SELECT 1 FROM organizations_ext_organizationuser m
			WHERE m.organization_id = o.id AND m.user_id = $2
		))`, projectID, currentAccountID(ctx)).
		Scan(&item.Name, &item.Organization, &item.Slug, &item.Platform, &item.TeamNames)
	return item, err
}

func (s *glitchTipV7Store) authenticateProject(ctx context.Context, projectID int64, key string) (project, error) {
	if !validEventID(key) {
		return project{}, pgx.ErrNoRows
	}
	item := project{ID: projectID}
	err := s.db.QueryRow(ctx, `
		SELECT p.name
		FROM projects_project p
		JOIN projects_projectkey k ON k.project_id = p.id
		WHERE p.id = $1 AND k.public_key = $2::text::uuid AND k.is_active AND NOT p.is_deleted`,
		projectID, key).Scan(&item.Name)
	return item, err
}

const glitchTipV7IssueQuery = `
	SELECT i.id, i.title, x.count, COALESCE(i.short_id, -1), x.status
	FROM issue_events_issue i
	JOIN projects_project p ON p.id = i.project_id
	JOIN issue_events_issueindex x ON x.issue_id = i.id AND x.organization_id = p.organization_id
	WHERE p.id = $1 AND NOT p.is_deleted AND NOT i.is_deleted`

func (s *glitchTipV7Store) issues(ctx context.Context, projectID int64, environment string) ([]issue, error) {
	rows, err := s.db.Query(ctx, glitchTipV7IssueQuery+`
		AND ($2 = '' OR EXISTS (
			SELECT 1 FROM issue_events_issuetag t
			JOIN issue_events_tagkey k ON k.id = t.tag_key_id
			JOIN issue_events_tagvalue v ON v.id = t.tag_value_id
			WHERE t.issue_id = i.id AND t.organization_id = p.organization_id
				AND k.key = 'environment' AND v.value = $2
		) OR EXISTS (
			-- GoodSentry releases before issue filtering recorded only the occurrence tag.
			SELECT 1 FROM issue_events_issueevent e WHERE e.issue_id = i.id
				AND e.organization_id = p.organization_id AND e.tags->>'environment' = $2
		))
		ORDER BY x.last_seen DESC, i.id DESC`, projectID, environment)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (issue, error) {
		return scanGlitchTipV7Issue(row)
	})
}

func (s *glitchTipV7Store) issue(ctx context.Context, projectID, issueID int64) (issue, error) {
	return scanGlitchTipV7Issue(s.db.QueryRow(ctx, glitchTipV7IssueQuery+` AND i.id = $2`, projectID, issueID))
}

func scanGlitchTipV7Issue(row pgx.Row) (issue, error) {
	var item issue
	err := row.Scan(&item.ID, &item.Title, &item.Count, &item.ShortNumber, &item.Status)
	return item, err
}

const glitchTipV7EventQuery = `
	SELECT replace(COALESCE(e.event_id, e.id)::text, '-', ''), e.title, e.timestamp, e.data, COALESCE(e.tags->>'environment', '')
	FROM issue_events_issueevent e
	JOIN issue_events_issue i ON i.id = e.issue_id
	JOIN projects_project p ON p.id = i.project_id AND p.organization_id = e.organization_id
	WHERE p.id = $1 AND i.id = $2 AND NOT p.is_deleted AND NOT i.is_deleted`

type glitchTipV7Data struct {
	eventDetails
	Message     string                 `json:"message,omitempty"`
	Logentry    *sentryMessage         `json:"logentry,omitempty"`
	Exception   *glitchTipV7Exceptions `json:"exception,omitempty"`
	CSP         *cspReport             `json:"csp,omitempty"`
	Environment string                 `json:"environment,omitempty"`
}

type glitchTipV7Exceptions struct {
	Values []sentryException `json:"values"`
}

func scanGlitchTipV7Event(row pgx.Row) (event, error) {
	var item event
	var raw json.RawMessage
	if err := row.Scan(&item.ID, &item.Message, &item.ReceivedAt, &raw, &item.Environment); err != nil {
		return event{}, err
	}

	// Existing events may contain older representations of optional fields.
	// A field that cannot be decoded should leave the rest of the event readable.
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return item, nil
	}
	item.Details = decodeEventDetails(fields["contexts"], fields["breadcrumbs"])
	if item.Environment == "" {
		item.Environment = eventEnvironment(fields["environment"])
	}
	var report *cspReport
	if json.Unmarshal(fields["csp"], &report) == nil && report != nil {
		item.CSP = report
		item.Type = "csp"
		return item, nil
	}
	if exceptions, err := decodeSentryExceptions(fields["exception"]); err == nil && len(exceptions) > 0 {
		exception := exceptions[len(exceptions)-1]
		item.Type = exception.Type
		item.Message = exception.Value
		item.Frames = exception.Stacktrace.Frames
		return item, nil
	}
	message, _ := sentryMessageText(fields["message"])
	if message == "" {
		message, _ = sentryMessageText(fields["logentry"])
	}
	if message != "" {
		item.Type = "message"
		item.Message = message
	}
	return item, nil
}

func (s *glitchTipV7Store) events(ctx context.Context, projectID, issueID int64) ([]event, error) {
	rows, err := s.db.Query(ctx, glitchTipV7EventQuery+` ORDER BY e.id DESC`, projectID, issueID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (event, error) {
		return scanGlitchTipV7Event(row)
	})
}

func (s *glitchTipV7Store) event(ctx context.Context, projectID, issueID int64, id string) (event, error) {
	return scanGlitchTipV7Event(s.db.QueryRow(ctx, glitchTipV7EventQuery+`
		AND (e.event_id = $3::text::uuid OR (e.event_id IS NULL AND e.id = $3::text::uuid))
		ORDER BY e.id DESC LIMIT 1`, projectID, issueID, id))
}

func (s *glitchTipV7Store) saveEvent(ctx context.Context, projectID int64, item event) (int64, error) {
	data := glitchTipV7Data{CSP: item.CSP, Environment: item.Environment}
	tags := map[string]string{}
	if item.Environment != "" {
		tags["environment"] = item.Environment
	}
	if item.Details != nil {
		data.eventDetails = *item.Details
	}
	if item.LogMessage != "" {
		data.Message = item.LogMessage
		data.Logentry = &sentryMessage{Formatted: item.LogMessage}
	}
	level := glitchTipV7Level(item.Level)
	issueAttributes := glitchTipV7IssueAttributes{
		kind: glitchTipV7Error, title: item.Message, metadata: map[string]string{},
	}
	switch {
	case item.CSP != nil:
		issueAttributes.kind = glitchTipV7CSP
		issueAttributes.transaction = item.CSP.EffectiveDirective
	case item.MessageOnly:
		issueAttributes.kind = glitchTipV7Message
	default:
		exception := sentryException{Type: item.Type, Value: item.Message}
		exception.Stacktrace.Frames = item.Frames
		if exception.Stacktrace.Frames == nil {
			exception.Stacktrace.Frames = []frame{}
		}
		data.Exception = &glitchTipV7Exceptions{Values: []sentryException{exception}}
		issueAttributes.metadata["type"] = item.Type
		issueAttributes.metadata["value"] = item.Message
		if item.Type != "" {
			issueAttributes.title = item.Type + ": " + item.Message
		}
	}
	if runes := []rune(issueAttributes.title); len(runes) > 255 {
		issueAttributes.title = string(runes[:255])
	}
	fingerprint := eventFingerprint(item)
	hash := hex.EncodeToString(fingerprint[:16])
	if item.GoGrouping.Default && issueAttributes.kind == glitchTipV7Error && item.Type != "" {
		issueAttributes.title, issueAttributes.transaction, hash = glitchTipGoGrouping(item)
	}
	var issueID int64
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Serialize GoodSentry writes in this project before checking for an SDK retry.
		var orgID int64
		err := tx.QueryRow(ctx, `
			SELECT organization_id FROM projects_project WHERE id = $1 AND NOT is_deleted FOR UPDATE`,
			projectID).Scan(&orgID)
		if err != nil {
			return err
		}
		var duplicate bool
		err = tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM issue_events_issueevent e
				JOIN issue_events_issue i ON i.id = e.issue_id
				WHERE e.organization_id = $1 AND e.event_id = $2::text::uuid AND i.project_id = $3
			)`, orgID, item.ID, projectID).Scan(&duplicate)
		if err != nil || duplicate {
			return err
		}

		now := time.Now().UTC()
		if err := registerGlitchTipEnvironment(ctx, tx, orgID, projectID, item.Environment, now); err != nil {
			return err
		}
		issueID, err = glitchTipV7Issue(ctx, tx, projectID, hash, now, issueAttributes)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO issue_events_issueevent (id, event_id, timestamp, issue_id, organization_id,
				type, level, title, transaction, data, tags, hashes)
			VALUES ($1::text::uuid, $2::text::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, ARRAY[$12]::text[])`,
			occurrenceID(now), item.ID, now, issueID, orgID, issueAttributes.kind, level, issueAttributes.title, issueAttributes.transaction, data, tags, hash)
		if err != nil {
			return err
		}
		if err := indexGlitchTipEnvironment(ctx, tx, orgID, issueID, item.Environment, now); err != nil {
			return err
		}
		searchText := strings.Join([]string{issueAttributes.title, item.ID}, " ")
		_, err = tx.Exec(ctx, `
			INSERT INTO issue_events_issueindex (issue_id, organization_id, last_seen, fts_document, level)
			VALUES ($1, $2, $3, to_tsvector('english', $4), $5)
			ON CONFLICT (issue_id, organization_id) DO UPDATE
			SET count = issue_events_issueindex.count + 1,
				last_seen = GREATEST(issue_events_issueindex.last_seen, EXCLUDED.last_seen),
				status = CASE WHEN issue_events_issueindex.status = $6 AND EXISTS (
					SELECT 1 FROM issue_events_issue WHERE id = $1 AND resolved_in_release_id IS NULL
				) THEN $7 ELSE issue_events_issueindex.status END`,
			issueID, orgID, now, searchText, level, issueResolved, issueUnresolved)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			UPDATE projects_project SET first_event = $2 WHERE id = $1 AND first_event IS NULL`,
			projectID, now)
		return err
	})
	return issueID, err
}

type glitchTipV7IssueAttributes struct {
	kind               int
	title, transaction string
	metadata           map[string]string
}

func glitchTipV7Issue(ctx context.Context, tx pgx.Tx, projectID int64, hash string, now time.Time, attributes glitchTipV7IssueAttributes) (int64, error) {
	var issueID int64
	err := tx.QueryRow(ctx, `
		SELECT issue_id FROM issue_events_issuehash
		WHERE project_id = $1 AND value = $2::text::uuid`, projectID, hash).Scan(&issueID)
	if !errors.Is(err, pgx.ErrNoRows) {
		return issueID, err
	}

	var shortID int
	err = tx.QueryRow(ctx, `
		INSERT INTO projects_projectcounter (project_id, value) VALUES ($1, 1)
		ON CONFLICT (project_id) DO UPDATE SET value = projects_projectcounter.value + 1
		RETURNING value`, projectID).Scan(&shortID)
	if err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO issue_events_issue (project_id, type, title, metadata, first_seen, short_id, is_public, is_deleted)
		VALUES ($1, $2, $3, $4, $5, $6, false, false) RETURNING id`,
		projectID, attributes.kind, attributes.title, attributes.metadata, now, shortID).Scan(&issueID)
	if err != nil {
		return 0, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO issue_events_issuehash (issue_id, project_id, value) VALUES ($1, $2, $3::text::uuid)`,
		issueID, projectID, hash)
	return issueID, err
}

// occurrenceID encodes server receipt time as a UUIDv7, the reference partition key.
// The client-supplied SDK event ID is stored separately.
func occurrenceID(receivedAt time.Time) string {
	id := randomBytes(16)
	var timestamp [8]byte
	binary.BigEndian.PutUint64(timestamp[:], uint64(receivedAt.UnixMilli()))
	copy(id[:6], timestamp[2:])
	id[6] = (id[6] & 0x0f) | 0x70
	id[8] = (id[8] & 0x3f) | 0x80
	return hex.EncodeToString(id)
}

func glitchTipV7Level(level string) int16 {
	switch level {
	case "sample":
		return 0
	case "debug":
		return 1
	case "info", "log":
		return 2
	case "warning":
		return 3
	case "fatal":
		return 5
	default:
		return 4
	}
}
