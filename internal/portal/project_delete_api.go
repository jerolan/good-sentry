package portal

import (
	"log/slog"
	"net/http"
)

func (p *portal) deleteProjectAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if session.accountID > 0 && !p.loginTransportAllowed(r) {
		writeAPIError(w, http.StatusForbidden, "Project deletion requires HTTPS")
		return
	}
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}
	orgID, orgSlug := parseOrganizationSelector(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	if !projectRESTSlugPattern.MatchString(projectSlug) {
		writeAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	var authenticated, scoped, member, permitted, deleted bool
	err := p.db.QueryRow(r.Context(), projectDeleteSQL,
		session.accountID, session.passwordVersion[:], token, projectAdminScope, orgID, orgSlug, projectSlug,
		[]int64{projectReadScope, projectReadScopes, projectReadScopes, projectReadScopes},
	).Scan(&authenticated, &scoped, &member, &permitted, &deleted)
	if err != nil {
		slog.ErrorContext(r.Context(), "project deletion failed")
		writeAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeAPIError(w, http.StatusForbidden, "The API token requires project:admin.")
	case !member:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeAPIError(w, http.StatusForbidden, "The project scope exceeds the organization's role.")
	case !deleted:
		writeAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// The pinned v7 PostgreSQL worker consumes the cleanup task on a switch back.
// Commit the logical deletion and its cleanup request together.
const projectDeletionSQL = `,
deleted_project AS (
	UPDATE projects_project p
	SET is_deleted = true
	FROM reachable_project target
	WHERE p.id = target.id AND NOT p.is_deleted
	RETURNING p.id
),
queued AS (
	INSERT INTO db_queuedtask (id, queue, data, status, created_at, priority)
	SELECT gen_random_uuid(), 'default', convert_to(jsonb_build_object(
		'func', 'apps.projects.tasks.delete_project',
		'args', jsonb_build_array(id),
		'kwargs', '{}'::jsonb,
		'queue', 'default',
		'priority', 0,
		'ts', extract(epoch FROM CURRENT_TIMESTAMP),
		'retries', 0,
		'unique', false,
		'unique_key', NULL,
		'ttl', NULL,
		'remove_unique_on_complete', true,
		'max_rescues', 0,
		'_rescue_count', 0,
		'run_after', NULL
	)::text, 'UTF8'), 'QUEUED', CURRENT_TIMESTAMP, 0
	FROM deleted_project
	RETURNING id
)
`

const projectDeleteSQL = scopedProjectAccessSQL + projectDeletionSQL + `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM organization_scope),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	EXISTS (SELECT 1 FROM queued)`
