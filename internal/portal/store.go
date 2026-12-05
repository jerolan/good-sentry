package portal

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type eventStore interface {
	projects(context.Context) ([]project, error)
	project(context.Context, int64) (project, error)
	projectKeys(context.Context, int64) ([]projectKey, error)
	projectReleases(context.Context, int64, string) ([]projectRelease, error)
	releaseDeployments(context.Context, int64, string) ([]releaseDeployment, error)
	releaseCommits(context.Context, int64, string) (releaseCommitList, error)
	repositories(context.Context, int64) ([]repository, error)
	projectEnvironments(context.Context, int64, environmentVisibility) ([]projectEnvironment, error)
	issueOrganizations(context.Context) ([]issueOrganization, error)
	lookupIssue(context.Context, string, string, int64) (issueLocation, error)
	authenticateProject(context.Context, int64, string) (project, error)
	issues(context.Context, int64, issueListOptions) ([]issue, error)
	issue(context.Context, int64, int64) (issue, error)
	issueAssignment(context.Context, int64, int64, bool) (issueAssignment, error)
	issueComments(context.Context, int64, int64, bool) ([]issueComment, error)
	issueTags(context.Context, int64, int64) ([]issueTagGroup, error)
	events(context.Context, int64, int64) ([]event, error)
	event(context.Context, int64, int64, string) (event, error)
	saveEvent(context.Context, int64, event) (int64, error)
	userReports(context.Context, int64, int64) ([]userReport, error)
	saveUserReport(context.Context, int64, userReport) error
}

type nativeStore struct {
	db          *pgxpool.Pool
	scrubPolicy EventScrubPolicy
}

type project struct {
	ID                       int64
	Name                     string
	WebhookURL               string
	OrganizationIngestPaused bool
	OrganizationDropRate     int
	IngestDropRate           int
	Organization             string
	OrganizationID           int64
	TeamNames                string
	Slug                     string
	Platform                 string
}

type issueListOptions struct {
	environment string
	status      *issueStatus
	sort        issueSort
	query       string
	tagKey      string
	tagValue    string
}

const issueTitleWildcard = `strpos($4, '*') > 0 AND i.title ILIKE '%' || replace($4, '*', '%') || '%'`

type issue struct {
	ID                int64
	Title             string
	Count             int64
	ShortNumber       int64
	ShortID           string
	Status            issueStatus
	ResolvedInRelease string
}

type event struct {
	ArchivedID  string
	ID          string
	Type        string
	Message     string
	ReceivedAt  time.Time
	Frames      []frame
	CSP         *cspReport
	Details     *eventDetails
	MessageOnly bool
	LogMessage  string
	sdkMessage  sdkMessageSource
	Level       string
	Environment string
	Release     string
	ReleaseLink bool
	Tags        map[string]string
	Grouping    issueGroupingHints
	debugImages map[string]uuid.UUID
}

type frame struct {
	Function string `json:"function"`
	Filename string `json:"filename"`
	Line     int    `json:"lineno"`
	Column   int    `json:"colno,omitempty"`
	AbsPath  string `json:"abs_path,omitempty"`
	Module   string `json:"module,omitempty"`
	InApp    bool   `json:"in_app,omitempty"`
}

// The optional JavaScript coordinates do not affect normal SDK ingestion.
func (f *frame) UnmarshalJSON(data []byte) error {
	type frameFields frame
	body := struct {
		*frameFields
		Column  json.RawMessage `json:"colno"`
		AbsPath json.RawMessage `json:"abs_path"`
	}{frameFields: (*frameFields)(f)}
	if err := json.Unmarshal(data, &body); err != nil {
		return err
	}
	_ = json.Unmarshal(body.Column, &f.Column)
	_ = json.Unmarshal(body.AbsPath, &f.AbsPath)
	return nil
}

func randomBytes(size int) []byte {
	key := make([]byte, size)
	rand.Read(key)
	return key
}

func randomEventID() string {
	id := randomBytes(16)
	id[6] = id[6]&0x0f | 0x40
	id[8] = id[8]&0x3f | 0x80
	return hex.EncodeToString(id)
}

func (s *nativeStore) projects(ctx context.Context) ([]project, error) {
	rows, err := s.db.Query(ctx, "SELECT id, name FROM projects ORDER BY id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (project, error) {
		var item project
		err := row.Scan(&item.ID, &item.Name)
		return item, err
	})
}

func (s *nativeStore) project(ctx context.Context, projectID int64) (project, error) {
	result := project{ID: projectID}
	err := s.db.QueryRow(ctx, `
		SELECT p.name, p.webhook_url, o.name, p.slug, p.platform, COALESCE((
			SELECT string_agg(t.slug, ', ' ORDER BY t.slug) FROM project_teams pt
			JOIN teams t ON t.id = pt.team_id WHERE pt.project_id = p.id
		), '')
		FROM projects p JOIN organizations o ON o.id = p.organization_id WHERE p.id = $1`, projectID).
		Scan(&result.Name, &result.WebhookURL, &result.Organization, &result.Slug, &result.Platform, &result.TeamNames)
	return result, err
}

func (s *nativeStore) authenticateProject(ctx context.Context, projectID int64, key string) (project, error) {
	selected := project{ID: projectID}
	err := s.db.QueryRow(ctx, `
		SELECT p.webhook_url FROM projects p JOIN project_keys k ON k.project_id = p.id
		WHERE p.id = $1 AND k.public_key = $2 AND k.revoked_at IS NULL`, projectID, key).
		Scan(&selected.WebhookURL)
	return selected, err
}

func (s *nativeStore) setWebhook(ctx context.Context, projectID int64, webhookURL string) error {
	var id int64
	return s.db.QueryRow(ctx, "UPDATE projects SET webhook_url = $2 WHERE id = $1 RETURNING id", projectID, webhookURL).Scan(&id)
}

func (s *nativeStore) issues(ctx context.Context, projectID int64, options issueListOptions) ([]issue, error) {
	rows, err := s.db.Query(ctx, `
		SELECT i.id, i.title, count(*), i.status
		FROM issues i JOIN events e ON (i.project_id, i.id) = (e.project_id, e.issue_id)
		WHERE i.project_id = $1 AND ($3::smallint IS NULL OR i.status = $3)
			AND ($2 = '' OR EXISTS (
			SELECT 1 FROM events candidate WHERE candidate.project_id = i.project_id
				AND candidate.issue_id = i.id AND candidate.environment = $2
		))
		AND ($4 = '' OR to_tsvector('english', i.title) @@ plainto_tsquery('english', $4)
			OR (`+nativeIssueFrameSearch+`)
			OR (`+issueTitleWildcard+`))
		AND ($5 = '' OR EXISTS (
			SELECT 1 FROM events tagged LEFT JOIN releases r ON r.id = tagged.release_id
			WHERE tagged.project_id = i.project_id AND tagged.issue_id = i.id
				AND (tagged.tags->>$5 = $6
					OR ($5 = 'environment' AND tagged.environment <> '' AND tagged.environment = $6)
					OR ($5 = 'release' AND r.version = $6))
		))
		GROUP BY i.id, i.title
		ORDER BY `+options.sort.nativeOrder+`, i.id DESC`, projectID, options.environment, options.status, options.query, options.tagKey, options.tagValue)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (issue, error) {
		var item issue
		err := row.Scan(&item.ID, &item.Title, &item.Count, &item.Status)
		item.ShortNumber = item.ID
		return item, err
	})
}

func (s *nativeStore) issue(ctx context.Context, projectID, issueID int64) (issue, error) {
	result := issue{ID: issueID, ShortNumber: issueID}
	err := s.db.QueryRow(ctx, `
		SELECT i.title, count(*), i.status, COALESCE(r.version, '')
		FROM issues i JOIN events e ON (i.project_id, i.id) = (e.project_id, e.issue_id)
		LEFT JOIN releases r ON r.id = i.resolved_in_release_id AND i.status = 1
		WHERE i.project_id = $1 AND i.id = $2
		GROUP BY i.id, i.title, r.version`, projectID, issueID).
		Scan(&result.Title, &result.Count, &result.Status, &result.ResolvedInRelease)
	return result, err
}

func (s *nativeStore) events(ctx context.Context, projectID, issueID int64) ([]event, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, message, received_at FROM events
		WHERE project_id = $1 AND issue_id = $2
		ORDER BY received_at DESC, id`, projectID, issueID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (event, error) {
		var item event
		err := row.Scan(&item.ID, &item.Message, &item.ReceivedAt)
		return item, err
	})
}

func (s *nativeStore) event(ctx context.Context, projectID, issueID int64, id string) (event, error) {
	result := event{ID: id}
	err := s.db.QueryRow(ctx, `
		SELECT e.message, e.exception_type, e.frames, e.received_at, e.csp_report, e.event_details,
			e.environment, COALESCE(r.version, ''), r.id IS NOT NULL, e.tags
		FROM events e LEFT JOIN releases r ON r.id = e.release_id
		WHERE e.project_id = $1 AND e.issue_id = $2 AND e.id = $3`, projectID, issueID, id).
		Scan(&result.Message, &result.Type, &result.Frames, &result.ReceivedAt, &result.CSP, &result.Details, &result.Environment, &result.Release, &result.ReleaseLink, &result.Tags)
	return result, err
}

var errDuplicateEvent = errors.New("duplicate event")

func (s *nativeStore) saveEvent(ctx context.Context, projectID int64, item event) (int64, error) {
	item = s.scrubPolicy.eventText(item)
	clearSourceMapPositions(item.Frames)
	item = s.scrubPolicy.eventFrames(item)
	item = s.scrubPolicy.eventCSP(item)
	// Persist an absent stack as an empty JSON array.
	if item.Frames == nil {
		item.Frames = []frame{}
	}

	fingerprint := eventFingerprint(item)
	var issueID int64

	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO issues (project_id, fingerprint, title) VALUES ($1, $2, $3)
			ON CONFLICT (project_id, fingerprint) DO UPDATE SET title = EXCLUDED.title
			RETURNING id`, projectID, fingerprint[:], item.Message).Scan(&issueID)
		if err != nil {
			return err
		}
		releaseID, err := registerNativeRelease(ctx, tx, projectID, releaseRegistration{Version: item.Release})
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO events (project_id, issue_id, id, message, exception_type, frames, csp_report, event_details, environment, release_id, tags)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10::bigint, 0), $11)
			ON CONFLICT (project_id, id) DO NOTHING`, projectID, issueID, item.ID, item.Message, item.Type, item.Frames, item.CSP, s.scrubPolicy.eventDetails(item.Details), item.Environment, releaseID, s.scrubPolicy.eventTags(item))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			// Roll back the issue upsert as well, including a new issue on a conflicting retry.
			return errDuplicateEvent
		}
		if item.Environment != "" {
			_, err = tx.Exec(ctx, `
				INSERT INTO project_environments (project_id, name) VALUES ($1, $2)
				ON CONFLICT (project_id, name) DO NOTHING`, projectID, item.Environment)
		}
		return err
	})
	if errors.Is(err, errDuplicateEvent) {
		return 0, nil
	}
	return issueID, err
}

func eventFingerprint(item event) [32]byte {
	var top frame
	if len(item.Frames) > 0 {
		top = item.Frames[len(item.Frames)-1]
	}
	identity, _ := json.Marshal([4]string{item.Type, item.Message, top.Function, top.Filename})
	return sha256.Sum256(identity)
}
