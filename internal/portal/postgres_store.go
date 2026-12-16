package portal

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type postgresStore struct {
	scrubPolicy       EventScrubPolicy
	db                *pgxpool.Pool
	operatorEmail     string
	browserSourceMaps *browserSourceMaps
	artifactUploads   *artifactUploads
}

const (
	issueKindMessage = 0
	issueKindError   = 1
	issueKindCSP     = 2
)

// CheckExistingSchema verifies the pinned persistence contract without mutating it.
func CheckExistingSchema(ctx context.Context, db *pgxpool.Pool) error {
	var ready bool
	err := db.QueryRow(ctx, `
		WITH required_columns(relation, columns) AS (
			VALUES
				('users_user', ARRAY['id', 'email', 'password', 'is_active']),
				('account_emailaddress', ARRAY['user_id', 'email', 'verified']),
				('organizations_ext_organization', ARRAY['id', 'slug', 'is_deleted']),
				('organizations_ext_organizationuser', ARRAY['user_id', 'organization_id', 'role']),
				('projects_project', ARRAY['id', 'organization_id', 'slug', 'is_deleted', 'scrub_config']),
				('projects_issueeventprojecthourlystatistic', ARRAY['project_id', 'organization_id', 'date', 'count']),
				('issue_events_issueindex', ARRAY['status']),
				('alerts_projectalert', ARRAY['id', 'project_id', 'created', 'name', 'quantity', 'timespan_minutes', 'uptime', 'environments']),
				('alerts_alertrecipient', ARRAY['id', 'alert_id', 'recipient_type', 'url', 'config', 'tags_to_add']),
				('alerts_notification', ARRAY['id', 'project_alert_id', 'created', 'is_sent']),
				('alerts_notification_issues', ARRAY['notification_id', 'issue_id'])
		)
		SELECT NOT EXISTS (
			SELECT 1 FROM required_columns r, unnest(r.columns) AS expected(name)
			WHERE NOT EXISTS (
				SELECT 1 FROM pg_attribute a
				WHERE a.attrelid = to_regclass(r.relation) AND a.attname = expected.name
					AND a.attnum > 0 AND NOT a.attisdropped
			)
		) AND to_regclass('issue_events_issueevent') IS NOT NULL
		  AND to_regprocedure('append_and_limit_tsvector(tsvector,text,integer,regconfig)') IS NOT NULL
		  AND to_regclass('issue_events_issuehash') IS NOT NULL
		  AND to_regclass('issue_events_userreport') IS NOT NULL
		  AND to_regclass('issue_events_comment') IS NOT NULL
		  AND to_regclass('projects_projectkey') IS NOT NULL
		  AND to_regclass('projects_projectcounter') IS NOT NULL
		  AND to_regclass('teams_team_projects') IS NOT NULL
		  AND to_regclass('environments_environmentproject') IS NOT NULL
		  AND to_regclass('issue_events_tagkey') IS NOT NULL
		  AND to_regclass('issue_events_tagvalue') IS NOT NULL
		  AND to_regclass('issue_events_issuetag') IS NOT NULL
		  AND to_regclass('mfa_authenticator') IS NOT NULL
		  AND to_regclass('releases_release_projects') IS NOT NULL
		  AND to_regclass('releases_releaseproject') IS NOT NULL
		  AND to_regclass('sourcecode_debugsymbolbundle') IS NOT NULL
		  AND to_regclass('releases_deploy') IS NOT NULL
		  AND to_regclass('sourcecode_repository') IS NOT NULL
		  AND to_regclass('api_tokens_apitoken') IS NOT NULL`).Scan(&ready)
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("required application tables, columns or functions are missing")
	}
	return nil
}

func (s *postgresStore) projects(ctx context.Context) ([]project, error) {
	return s.projectsForOrganization(ctx, nil)
}

func (s *postgresStore) projectsForOrganization(ctx context.Context, slug *string) ([]project, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.name FROM projects_project p
		JOIN organizations_ext_organization o ON o.id = p.organization_id
		WHERE NOT p.is_deleted AND NOT o.is_deleted AND ($2::text IS NULL OR o.slug = $2)
		AND ($1::bigint = 0 OR EXISTS (
			SELECT 1 FROM organizations_ext_organizationuser m
			WHERE m.organization_id = o.id AND m.user_id = $1
		)) ORDER BY p.id`, currentAccountID(ctx), slug)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (project, error) {
		var item project
		err := row.Scan(&item.ID, &item.Name)
		return item, err
	})
}

func (s *postgresStore) project(ctx context.Context, projectID int64) (project, error) {
	item := project{ID: projectID}
	err := s.db.QueryRow(ctx, `
		SELECT p.name, o.name, o.id, p.slug, COALESCE(p.platform, ''), COALESCE((
			SELECT string_agg(t.slug, ', ' ORDER BY t.slug) FROM teams_team_projects pt
			JOIN teams_team t ON t.id = pt.team_id WHERE pt.project_id = p.id
		), '')
		FROM projects_project p
		JOIN organizations_ext_organization o ON o.id = p.organization_id
		WHERE p.id = $1 AND NOT p.is_deleted AND NOT o.is_deleted AND ($2::bigint = 0 OR EXISTS (
			SELECT 1 FROM organizations_ext_organizationuser m
			WHERE m.organization_id = o.id AND m.user_id = $2
		))`, projectID, currentAccountID(ctx)).
		Scan(&item.Name, &item.Organization, &item.OrganizationID, &item.Slug, &item.Platform, &item.TeamNames)
	return item, err
}

func (s *postgresStore) authenticateProject(ctx context.Context, projectID int64, key string) (project, error) {
	if !validEventID(key) {
		return project{}, pgx.ErrNoRows
	}
	var item project
	err := s.db.QueryRow(ctx, `
		SELECT p.id, p.name, NOT o.is_accepting_events, o.event_throttle_rate, p.event_throttle_rate
		FROM projects_project p
		JOIN organizations_ext_organization o ON o.id = p.organization_id
		JOIN projects_projectkey k ON k.project_id = p.id
		WHERE ($1::bigint = 0 OR p.id = $1) AND k.public_key = $2::text::uuid
			AND k.is_active AND NOT p.is_deleted AND NOT o.is_deleted`,
		projectID, key).Scan(&item.ID, &item.Name, &item.OrganizationIngestPaused, &item.OrganizationDropRate, &item.IngestDropRate)
	return item, err
}

const postgresIssueFieldsSQL = "SELECT i.id, i.title, x.count, COALESCE(i.short_id, -1), x.status"
const postgresIssueScopeSQL = `
	FROM issue_events_issue i
	JOIN projects_project p ON p.id = i.project_id
	JOIN issue_events_issueindex x ON x.issue_id = i.id AND x.organization_id = p.organization_id
	WHERE p.id = $1 AND NOT p.is_deleted AND NOT i.is_deleted`

func (s *postgresStore) issues(ctx context.Context, projectID int64, options issueListOptions) ([]issue, error) {
	rows, err := s.db.Query(ctx, postgresIssueFieldsSQL+postgresIssueScopeSQL+`
		AND ($3::smallint IS NULL OR x.status = $3)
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
		AND ($4 = '' OR x.fts_document @@ plainto_tsquery('english', $4)
			OR (`+issueTitleWildcard+`))
		AND ($5 = '' OR EXISTS (
			SELECT 1 FROM issue_events_issuetag t
			JOIN issue_events_tagkey k ON k.id = t.tag_key_id
			JOIN issue_events_tagvalue v ON v.id = t.tag_value_id
			WHERE t.issue_id = i.id AND t.organization_id = p.organization_id
				AND k.key = $5 AND v.value = $6
		))
		ORDER BY `+options.sort.sharedOrder+`, i.id DESC`, projectID, options.environment, options.status, options.query, options.tagKey, options.tagValue)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (issue, error) {
		return scanStoredIssue(row)
	})
}

func (s *postgresStore) issue(ctx context.Context, projectID, issueID int64) (issue, error) {
	var item issue
	err := s.db.QueryRow(ctx, postgresIssueFieldsSQL+`,
		COALESCE((SELECT r.version FROM releases_release r
			WHERE x.status = 1 AND r.id = i.resolved_in_release_id AND r.organization_id = p.organization_id), '')
	`+postgresIssueScopeSQL+` AND i.id = $2`, projectID, issueID).
		Scan(&item.ID, &item.Title, &item.Count, &item.ShortNumber, &item.Status, &item.ResolvedInRelease)
	return item, err
}

func scanStoredIssue(row pgx.Row) (issue, error) {
	var item issue
	err := row.Scan(&item.ID, &item.Title, &item.Count, &item.ShortNumber, &item.Status)
	return item, err
}

const storedEventQuerySQL = `
	SELECT replace(COALESCE(e.event_id, e.id)::text, '-', ''), e.title, e.timestamp, e.data, COALESCE(e.tags->>'environment', ''),
		COALESCE(r.version, e.tags->>'release', ''), EXISTS (
			SELECT 1 FROM releases_release_projects rp WHERE rp.release_id = r.id AND rp.project_id = p.id
		), e.tags
	FROM issue_events_issueevent e
	JOIN issue_events_issue i ON i.id = e.issue_id
	JOIN projects_project p ON p.id = i.project_id AND p.organization_id = e.organization_id
	LEFT JOIN releases_release r ON r.id = e.release_id AND r.organization_id = e.organization_id
	WHERE p.id = $1 AND i.id = $2 AND NOT p.is_deleted AND NOT i.is_deleted`

type storedEventPayload struct {
	Platform string `json:"platform,omitempty"`
	eventDetails
	Message     string               `json:"message,omitempty"`
	Logentry    *sentryMessage       `json:"logentry,omitempty"`
	Exception   *storedExceptionList `json:"exception,omitempty"`
	CSP         *cspReport           `json:"csp,omitempty"`
	Environment string               `json:"environment,omitempty"`
	Release     string               `json:"release,omitempty"`
}

type storedExceptionList struct {
	Values []sentryException `json:"values"`
}

func scanStoredEvent(row pgx.Row) (event, error) {
	var item event
	var raw, rawTags json.RawMessage
	if err := row.Scan(&item.ID, &item.Message, &item.ReceivedAt, &raw, &item.Environment, &item.Release, &item.ReleaseLink, &rawTags); err != nil {
		return event{}, err
	}
	return decodeStoredEvent(item, raw, rawTags), nil
}

func decodeStoredEvent(item event, raw, rawTags json.RawMessage) event {
	item.Tags = readSDKTags(rawTags)

	// Existing events may contain older representations of optional fields.
	// A field that cannot be decoded should leave the rest of the event readable.
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return item
	}
	item.Details = (rawEventDetails{
		Contexts:    fields["contexts"],
		Breadcrumbs: fields["breadcrumbs"],
		Extra:       fields["extra"],
		User:        fields["user"],
		Request:     fields["request"],
		SDK:         fields["sdk"],
		Modules:     fields["modules"],
	}).decode()
	if item.Environment == "" {
		item.Environment = eventLabel(fields["environment"])
	}
	var report *cspReport
	if json.Unmarshal(fields["csp"], &report) == nil && report != nil {
		item.CSP = report
		item.Type = "csp"
		return item
	}
	if exceptions, err := decodeSentryExceptions(fields["exception"]); err == nil && len(exceptions) > 0 {
		loadSourceExcerpts(fields["exception"], exceptions)
		if len(exceptions) > 1 {
			item.causes = exceptions[:len(exceptions)-1]
		}
		exception := exceptions[len(exceptions)-1]
		item.Type = exception.Type
		item.Message = exception.Value
		item.Frames = exception.Stacktrace.Frames
		return item
	}
	message, _ := sentryMessageText(fields["message"])
	if message == "" {
		message, _ = sentryMessageText(fields["logentry"])
	}
	if message != "" {
		item.Type = "message"
		item.Message = message
	}
	return item
}

func (s *postgresStore) events(ctx context.Context, projectID, issueID int64) ([]event, error) {
	rows, err := s.db.Query(ctx, storedEventQuerySQL+` ORDER BY e.id DESC`, projectID, issueID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (event, error) {
		return scanStoredEvent(row)
	})
}

func (s *postgresStore) event(ctx context.Context, projectID, issueID int64, id string) (event, error) {
	return scanStoredEvent(s.db.QueryRow(ctx, storedEventQuerySQL+`
		AND (e.event_id = $3::text::uuid OR (e.event_id IS NULL AND e.id = $3::text::uuid))
		ORDER BY e.id DESC LIMIT 1`, projectID, issueID, id))
}

func eventStorageData(item event) (storedEventPayload, storedIssueAttributes, string) {
	data := storedEventPayload{CSP: item.CSP, Environment: item.Environment, Release: item.Release}
	if item.browserEnvelope {
		data.Platform = "javascript"
	}
	if item.LogMessage != "" {
		data.Message = item.LogMessage
		data.Logentry = &sentryMessage{Formatted: item.LogMessage}
	}
	issueAttributes := storedIssueAttributes{
		kind: issueKindError, title: item.Message, metadata: map[string]string{},
	}
	switch {
	case item.CSP != nil:
		issueAttributes.kind = issueKindCSP
		issueAttributes.transaction = item.CSP.EffectiveDirective
	case item.MessageOnly:
		issueAttributes.kind = issueKindMessage
	default:
		exception := sentryException{Type: item.Type, Value: item.Message}
		exception.Stacktrace.Frames = item.Frames
		if exception.Stacktrace.Frames == nil {
			exception.Stacktrace.Frames = []frame{}
		}
		values := make([]sentryException, len(item.causes)+1)
		copy(values, item.causes)
		values[len(item.causes)] = exception
		data.Exception = &storedExceptionList{Values: values}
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
	if item.Grouping.UseReference && issueAttributes.kind == issueKindError && item.Type != "" {
		issueAttributes.title, issueAttributes.transaction, hash = errorGrouping(item)
	}
	return data, issueAttributes, hash
}

func (s *postgresStore) saveEvent(ctx context.Context, projectID int64, item event) (int64, error) {
	resolved := s.resolveBrowserSourceMaps(ctx, projectID, item)
	if resolved == nil {
		clearSourceMapPositions(item.Frames)
	}
	var issueID int64
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		// Serialize GoodSentry writes in this project before checking for an SDK retry.
		var orgID int64
		var projectScrub json.RawMessage
		var anonymizeIP bool
		err := tx.QueryRow(ctx, `
			SELECT p.organization_id, p.scrub_config, p.scrub_ip_addresses OR o.scrub_ip_addresses
			FROM projects_project p
			JOIN organizations_ext_organization o ON o.id = p.organization_id
			WHERE p.id = $1 AND NOT p.is_deleted FOR UPDATE OF p`,
			projectID).Scan(&orgID, &projectScrub, &anonymizeIP)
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

		item.applyClientAddress(anonymizeIP)
		scrubPolicy := s.scrubPolicy
		if len(projectScrub) > 0 && string(projectScrub) != "null" {
			scrubPolicy, err = ParseEventScrubPolicy(string(projectScrub))
			if err != nil {
				// Keep the occurrence and withhold fields that need a valid policy.
				item.Tags = nil
				item.Details = nil
				item = fallbackEventPolicy.eventCSP(item.withFilteredText())
				item = fallbackEventPolicy.eventFrames(item)
				resolved = fallbackEventPolicy.scrubFrames(resolved)
			}
		}
		item = scrubPolicy.eventText(item)
		item = scrubPolicy.eventFrames(item)
		item = scrubPolicy.eventCSP(item)
		tags := scrubPolicy.eventTags(item)
		data, issueAttributes, hash := eventStorageData(item)
		if resolved != nil {
			exception := &data.Exception.Values[len(data.Exception.Values)-1]
			exception.RawStacktrace = &sentryStackTrace{Frames: item.Frames}
			exception.Stacktrace.Frames = scrubPolicy.scrubFrames(resolved)
		}
		level := eventStorageLevel(item.Level)
		if details := scrubPolicy.eventDetails(item.Details); details != nil {
			data.eventDetails = *details
			addEventUserTags(tags, details.User)
			data.Contexts = storedSDKContexts(details.Contexts, item.browserEnvelope)
		}
		now := time.Now().UTC()
		if err := registerEnvironment(ctx, tx, orgID, projectID, item.Environment, now); err != nil {
			return err
		}
		releaseID, err := registerRelease(ctx, tx, orgID, projectID, releaseRegistration{Version: item.Release}, now)
		if err != nil {
			return err
		}
		issueID, err = postgresIssue(ctx, tx, projectID, hash, now, issueAttributes, releaseID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO issue_events_issueevent (id, event_id, timestamp, issue_id, organization_id,
				type, level, title, transaction, data, tags, hashes, release_id)
			VALUES ($1::text::uuid, $2::text::uuid, $3, $4, $5, $6, $7, $8, $9, $10, $11, ARRAY[$12]::text[], NULLIF($13::bigint, 0))`,
			occurrenceID(now), item.ID, now, issueID, orgID, issueAttributes.kind, level, issueAttributes.title, issueAttributes.transaction, data, tags, hash, releaseID)
		if err != nil {
			return err
		}
		if err := indexTags(ctx, tx, orgID, issueID, tags, now); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO issue_events_issueaggregate (issue_id, organization_id, date, count)
			VALUES ($1, $2, $3, 1)
			ON CONFLICT (issue_id, organization_id, date) DO UPDATE
			SET count = issue_events_issueaggregate.count + 1`, issueID, orgID, now.UTC().Truncate(time.Hour))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO projects_issueeventprojecthourlystatistic AS hourly (project_id, organization_id, date, count)
			VALUES ($1, $2, $3, 1)
			ON CONFLICT (project_id, organization_id, date) DO UPDATE
			SET count = COALESCE(hourly.count, 0) + 1`, projectID, orgID, now.UTC().Truncate(time.Hour))
		if err != nil {
			return err
		}
		searchText := item.issueSearchText(issueAttributes.title)
		_, err = tx.Exec(ctx, `
			WITH refreshed AS (
				INSERT INTO issue_events_issueindex (issue_id, organization_id, last_seen, fts_document, level, last_release_id)
				VALUES ($1, $2, $3, to_tsvector('english', $4 || ' ' || $9::text), $5, NULLIF($8::bigint, 0))
				ON CONFLICT (issue_id, organization_id) DO UPDATE
				SET count = issue_events_issueindex.count + 1,
					last_seen = GREATEST(issue_events_issueindex.last_seen, EXCLUDED.last_seen),
					last_release_id = COALESCE(EXCLUDED.last_release_id, issue_events_issueindex.last_release_id),
					fts_document = append_and_limit_tsvector(issue_events_issueindex.fts_document, $4, 3800, 'english'::regconfig),
					status = CASE WHEN issue_events_issueindex.status = $6 AND EXISTS (
						SELECT 1 FROM issue_events_issue WHERE id = $1 AND (
							resolved_in_release_id IS NULL OR ($8 <> 0 AND resolved_in_release_id <> $8)
						)
					) THEN $7 ELSE issue_events_issueindex.status END
				RETURNING status
			)
			UPDATE issue_events_issue i SET resolved_in_release_id = NULL
			FROM refreshed WHERE i.id = $1 AND i.resolved_in_release_id IS NOT NULL AND refreshed.status = $7`,
			issueID, orgID, now, searchText, level, issueResolved, issueUnresolved, releaseID, item.ID)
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

func indexTags(ctx context.Context, tx pgx.Tx, organizationID, issueID int64, tags map[string]string, received time.Time) error {
	if len(tags) == 0 {
		return nil
	}
	keys := make([]string, 0, len(tags))
	values := make([]string, 0, len(tags))
	for key, value := range tags {
		keys = append(keys, key)
		values = append(values, value)
	}

	// Concurrent projects may introduce the same tag values under different keys.
	// Reserve each dictionary in a consistent order before updating issue counts.
	if _, err := tx.Exec(ctx, `
		INSERT INTO issue_events_tagkey (key)
		SELECT key FROM unnest($1::text[]) AS names(key) ORDER BY key
		ON CONFLICT (key) DO NOTHING`, keys); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO issue_events_tagvalue (value)
		SELECT DISTINCT value FROM unnest($1::text[]) AS names(value) ORDER BY value
		ON CONFLICT (value) DO NOTHING`, values); err != nil {
		return err
	}
	day := received.UTC().Truncate(24 * time.Hour)
	_, err := tx.Exec(ctx, `
		INSERT INTO issue_events_issuetag (date, issue_id, organization_id, tag_key_id, tag_value_id, count)
		SELECT $1, $2, $3, k.id, v.id, 1 FROM unnest($4::text[], $5::text[]) AS tags(key, value)
		JOIN issue_events_tagkey k ON k.key = tags.key
		JOIN issue_events_tagvalue v ON v.value = tags.value
		ON CONFLICT (issue_id, organization_id, tag_key_id, tag_value_id, date)
		DO UPDATE SET count = issue_events_issuetag.count + 1`, day, issueID, organizationID, keys, values)
	return err
}

type storedIssueAttributes struct {
	kind               int
	title, transaction string
	metadata           map[string]string
}

func postgresIssue(ctx context.Context, tx pgx.Tx, projectID int64, hash string, now time.Time, attributes storedIssueAttributes, releaseID int64) (int64, error) {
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
		INSERT INTO issue_events_issue (project_id, type, title, metadata, first_seen, short_id, is_public, is_deleted, first_release_id)
		VALUES ($1, $2, $3, $4, $5, $6, false, false, NULLIF($7::bigint, 0)) RETURNING id`,
		projectID, attributes.kind, attributes.title, attributes.metadata, now, shortID, releaseID).Scan(&issueID)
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

func eventStorageLevel(level string) int16 {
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
