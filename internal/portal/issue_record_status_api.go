package portal

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

var issueRecordStatusLockSQL = issueEventAccessSQL + `,
target AS (
	SELECT project.id
	FROM visible_issue scope JOIN projects_project project ON project.id = scope.project_id
	WHERE $9::boolean
	FOR UPDATE OF project
)
` + issueRecordAccessResultSQL + `,
	EXISTS (SELECT 1 FROM visible_issue),
	COALESCE((SELECT id FROM target), 0)
`

var issueRecordStatusWriteSQL = issueEventAccessSQL + `,
named_release AS (
	SELECT release.id
	FROM visible_issue scope
	JOIN releases_release release ON release.organization_id = scope.organization_id
	WHERE scope.project_id = $9 AND $11::text <> '' AND release.version = $11
	FOR KEY SHARE OF release
), next_release AS (
	SELECT release.id
	FROM visible_issue scope
	JOIN releases_release_projects linked ON linked.project_id = scope.project_id
	JOIN releases_release release ON release.id = linked.release_id AND release.organization_id = scope.organization_id
	WHERE scope.project_id = $9 AND $12::boolean AND $11::text = ''
	ORDER BY release.created DESC, release.id DESC LIMIT 1
	FOR KEY SHARE OF release
), selected_release AS (
	SELECT id FROM named_release
	UNION ALL
	SELECT id FROM next_release
), changed AS (
	UPDATE issue_events_issueindex observed SET status = $10
	FROM visible_issue scope LEFT JOIN selected_release ON true
	WHERE scope.project_id = $9 AND observed.issue_id = scope.id AND observed.organization_id = scope.organization_id
	RETURNING observed.issue_id, selected_release.id AS release_id
), release_resolution AS (
	UPDATE issue_events_issue issue SET resolved_in_release_id = changed.release_id
	FROM changed WHERE issue.id = changed.issue_id AND ($10::smallint <> 1 OR changed.release_id IS NOT NULL)
	RETURNING issue.id
)
` + issueRecordAccessResultSQL + `, EXISTS (SELECT 1 FROM changed), false
`

var issueRecordAssigneeWriteSQL = issueEventAccessSQL + `,
selected_team AS (
	SELECT team.id
	FROM visible_issue scope
	JOIN teams_team team ON team.organization_id = scope.organization_id
	WHERE scope.project_id = $9 AND team.slug = $10::text
	FOR KEY SHARE OF team
), selected_person AS (
	SELECT membership.id
	FROM visible_issue scope
	JOIN organizations_ext_organizationuser membership ON membership.organization_id = scope.organization_id
	JOIN users_user account ON account.id = membership.user_id
	WHERE scope.project_id = $9 AND (account.id = $11::bigint OR account.email = $12::text)
	FOR KEY SHARE OF membership
), changed AS (
	UPDATE issue_events_issue issue SET assigned_to_org_user_id = (SELECT id FROM selected_person),
		assigned_to_team_id = (SELECT id FROM selected_team)
	FROM visible_issue scope
	WHERE scope.project_id = $9 AND issue.id = scope.id AND NOT issue.is_deleted
		AND ($10::text IS NULL OR EXISTS (SELECT 1 FROM selected_team))
		AND (($11::bigint IS NULL AND $12::text IS NULL) OR EXISTS (SELECT 1 FROM selected_person))
	RETURNING issue.id
)
` + issueRecordAccessResultSQL + `, EXISTS (SELECT 1 FROM changed),
	EXISTS (SELECT 1 FROM visible_issue) AND (
		($10::text IS NOT NULL AND NOT EXISTS (SELECT 1 FROM selected_team))
		OR (($11::bigint IS NOT NULL OR $12::text IS NOT NULL) AND NOT EXISTS (SELECT 1 FROM selected_person))
	)
`

type issueRecordStatusInput struct {
	status      issueStatus
	release     string
	nextRelease bool
}

func readIssueRecordStatus(fields map[string]json.RawMessage) (issueRecordStatusInput, bool) {
	var name string
	if json.Unmarshal(fields["status"], &name) != nil {
		return issueRecordStatusInput{}, false
	}
	nextRelease := name == "resolvedInNextRelease"
	if nextRelease {
		name = "resolved"
	}
	status, valid := parseBulkIssueStatus(name)
	if !valid {
		return issueRecordStatusInput{}, false
	}
	input := issueRecordStatusInput{status: status, nextRelease: nextRelease}
	if len(fields) == 1 {
		return input, true
	}
	var details map[string]json.RawMessage
	if status != issueResolved || len(fields) != 2 ||
		json.Unmarshal(fields["statusDetails"], &details) != nil || len(details) != 1 {
		return issueRecordStatusInput{}, false
	}
	if named, present := details["inRelease"]; present {
		if json.Unmarshal(named, &input.release) != nil ||
			input.release == "" || strings.ContainsRune(input.release, 0) {
			return issueRecordStatusInput{}, false
		}
		input.nextRelease = false
		return input, true
	}
	var next *bool
	if json.Unmarshal(details["inNextRelease"], &next) != nil {
		return issueRecordStatusInput{}, false
	}
	input.nextRelease = input.nextRelease || (next != nil && *next)
	return input, true
}

type issueRecordUpdateInput struct {
	status      *issueRecordStatusInput
	teamSlug    *string
	personID    *int64
	personEmail *string
}

func readIssueRecordUpdate(w http.ResponseWriter, r *http.Request) (issueRecordUpdateInput, int) {
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	if assignee, present := fields["assignedTo"]; present {
		var value *string
		if len(fields) != 1 || json.Unmarshal(assignee, &value) != nil {
			return issueRecordUpdateInput{}, http.StatusUnprocessableEntity
		}
		if value == nil || *value == "" {
			return issueRecordUpdateInput{}, 0
		}
		if strings.ContainsRune(*value, 0) {
			return issueRecordUpdateInput{}, http.StatusUnprocessableEntity
		}
		if slug, team := strings.CutPrefix(*value, "team:"); team {
			return issueRecordUpdateInput{teamSlug: &slug}, 0
		}
		if raw, person := strings.CutPrefix(*value, "user:"); person {
			id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
			if errors.Is(err, strconv.ErrRange) {
				id = 0
			} else if err != nil {
				return issueRecordUpdateInput{}, http.StatusBadRequest
			}
			return issueRecordUpdateInput{personID: &id}, 0
		}
		return issueRecordUpdateInput{personEmail: value}, 0
	}
	status, valid := readIssueRecordStatus(fields)
	if !valid {
		return issueRecordUpdateInput{}, http.StatusUnprocessableEntity
	}
	return issueRecordUpdateInput{status: &status}, 0
}

func (p *portal) issueRecordUpdateAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	organization := r.PathValue("organization")
	orgID, orgSlug := glitchTipAPIOrganization(organization)
	issueID, parseErr := strconv.ParseUint(r.PathValue("issue"), 10, 63)
	if parseErr != nil {
		issueID = 0
	}

	input, validationStatus := readIssueRecordUpdate(w, r)
	arguments := []any{session.accountID, session.passwordVersion[:], token, glitchTipEventWriteScopes,
		organization != "", orgID, orgSlug, int64(issueID)}
	ctx := r.Context()
	var authenticated, allowed, orgVisible, issueVisible, written, targetMissing bool
	var raw json.RawMessage
	var slug string
	var shortID int64
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var projectID int64
		if err := tx.QueryRow(ctx, issueRecordStatusLockSQL, append(arguments, validationStatus == 0)...).
			Scan(&authenticated, &allowed, &orgVisible, &issueVisible, &projectID); err != nil || projectID == 0 {
			return err
		}
		// The capture writer holds this project lock. Recheck write scope after taking it.
		query := issueRecordAssigneeWriteSQL
		mutation := []any{projectID, input.teamSlug, input.personID, input.personEmail}
		if status := input.status; status != nil {
			query = issueRecordStatusWriteSQL
			mutation = []any{projectID, status.status, status.release, status.nextRelease}
		}
		if err := tx.QueryRow(ctx, query, append(arguments, mutation...)...).
			Scan(&authenticated, &allowed, &orgVisible, &written, &targetMissing); err != nil || !written {
			return err
		}
		if err := tx.QueryRow(ctx, issueRecordDetailSQL,
			append(arguments, strings.TrimRight(p.publicURL.String(), "/"))...).
			Scan(&authenticated, &allowed, &orgVisible, &raw, &slug, &shortID); err != nil {
			return err
		}
		if len(raw) == 0 {
			// Losing write access before the response is built also rolls back the write.
			return pgx.ErrNoRows
		}
		return nil
	})
	switch {
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		readError(w, r, "update issue", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case issueID == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	case !allowed:
		detail := "Permission denied"
		if organization != "" {
			detail = "Permission denied. This endpoint requires one of ['event:admin', 'event:write']; your token grants none of them."
		}
		writeGlitchTipAPIError(w, http.StatusForbidden, detail)
	case !orgVisible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !issueVisible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	case validationStatus == http.StatusBadRequest:
		writeGlitchTipAPIError(w, validationStatus, "Invalid assignedTo format")
	case validationStatus != 0:
		writeGlitchTipAPIError(w, validationStatus, "Provide an issue status, a release resolution, or an assignee.")
	case targetMissing:
		detail := "User is not a member of this organization"
		if input.teamSlug != nil {
			detail = "Team not found"
		}
		writeGlitchTipAPIError(w, http.StatusNotFound, detail)
	case !written || len(raw) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	default:
		writeIssueRecordDocument(w, r, raw, slug, shortID)
	}
}
