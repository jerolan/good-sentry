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
` + issueRecordAccessResultSQL + `, EXISTS (SELECT 1 FROM changed)
`

type issueRecordStatusInput struct {
	status      issueStatus
	release     string
	nextRelease bool
}

func readIssueRecordStatus(w http.ResponseWriter, r *http.Request) (issueRecordStatusInput, bool) {
	fields := readGlitchTipAPIFields(w, r, 16<<10)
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

func (p *portal) issueRecordStatusAPI(w http.ResponseWriter, r *http.Request) {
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

	input, valid := readIssueRecordStatus(w, r)
	arguments := []any{session.accountID, session.passwordVersion[:], token, glitchTipEventWriteScopes,
		organization != "", orgID, orgSlug, int64(issueID)}
	ctx := r.Context()
	var authenticated, allowed, orgVisible, issueVisible, written bool
	var raw json.RawMessage
	var slug string
	var shortID int64
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var projectID int64
		if err := tx.QueryRow(ctx, issueRecordStatusLockSQL, append(arguments, valid)...).
			Scan(&authenticated, &allowed, &orgVisible, &issueVisible, &projectID); err != nil || projectID == 0 {
			return err
		}
		// The capture writer holds this project lock. Recheck write scope after taking it.
		if err := tx.QueryRow(ctx, issueRecordStatusWriteSQL, append(arguments, projectID, input.status, input.release, input.nextRelease)...).
			Scan(&authenticated, &allowed, &orgVisible, &written); err != nil || !written {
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
		readError(w, r, "update issue status", err)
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
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Provide an issue status or resolve the issue in a release.")
	case !written || len(raw) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not Found")
	default:
		writeIssueRecordDocument(w, r, raw, slug, shortID)
	}
}
