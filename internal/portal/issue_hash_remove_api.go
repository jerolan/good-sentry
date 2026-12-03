package portal

import (
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

const issueHashRemoveScope = 1 << 9

const issueHashRemoveLockSQL = issueHashOrganizationScopeSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_organization),
	COALESCE((
		SELECT project.id
		FROM visible_organization organization
		JOIN projects_project project ON project.organization_id = organization.id
		JOIN issue_events_issue issue ON issue.project_id = project.id
		WHERE $8::boolean AND issue.id = $7 AND NOT issue.is_deleted AND NOT project.is_deleted
		FOR UPDATE OF project
	), 0)
`

const issueHashRemoveSQL = issueHashOrganizationScopeSQL + `,
removed AS (
	DELETE FROM issue_events_issuehash hash_record
	USING visible_organization organization, projects_project project, issue_events_issue issue
	WHERE project.id = $8 AND project.organization_id = organization.id AND NOT project.is_deleted
		AND issue.id = $7 AND issue.project_id = project.id AND NOT issue.is_deleted
		AND hash_record.issue_id = issue.id AND hash_record.project_id = project.id
		AND hash_record.value = ANY($9::uuid[])
	RETURNING hash_record.value
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM visible_organization)
`

type issueHashRemovalAccess struct {
	authenticated bool
	allowed       bool
	organization  bool
}

func (p *portal) issueHashRemoveAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	ids, valid := issueHashIDs(r.URL.Query()["id"])
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	arguments := []any{session.accountID, session.passwordVersion[:], token, issueHashRemoveScope,
		orgID, orgSlug, positiveID(r.PathValue("issue"))}
	ctx := r.Context()
	var access issueHashRemovalAccess
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var projectID int64
		if err := tx.QueryRow(ctx, issueHashRemoveLockSQL, append(arguments, valid)...).
			Scan(&access.authenticated, &access.allowed, &access.organization, &projectID); err != nil {
			return err
		}
		if projectID == 0 {
			return nil
		}
		// SDK ingestion takes this project row lock before resolving grouping hashes.
		// Recheck the event scope after waiting, in the same statement that removes the mapping.
		return tx.QueryRow(ctx, issueHashRemoveSQL, append(arguments, projectID, ids)...).
			Scan(&access.authenticated, &access.allowed, &access.organization)
	})
	switch {
	case err != nil:
		readError(w, r, "remove issue grouping hashes", err)
	case !access.authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Provide one or more hash UUIDs.")
	case !access.allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden,
			"Permission denied. This endpoint requires one of ['event:admin']; your token grants none of them.")
	case !access.organization:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	default:
		w.WriteHeader(http.StatusAccepted)
	}
}

func issueHashIDs(values []string) ([]pgtype.UUID, bool) {
	if len(values) == 0 {
		return nil, false
	}
	ids := make([]pgtype.UUID, 0, len(values))
	for _, value := range values {
		var id pgtype.UUID
		if id.Scan(value) != nil || !id.Valid {
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}
