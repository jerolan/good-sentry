package portal

import (
	"log/slog"
	"net/http"
)

func (p *portal) deleteProjectAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	projectSlug := r.PathValue("project")
	if !projectRESTSlugPattern.MatchString(projectSlug) {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}

	var authenticated, scoped, member, permitted, deleted bool
	err := p.db.QueryRow(r.Context(), glitchTipProjectDeleteSQL,
		token, glitchTipProjectAdminScope, orgID, orgSlug, projectSlug,
	).Scan(&authenticated, &scoped, &member, &permitted, &deleted)
	if err != nil {
		slog.ErrorContext(r.Context(), "project deletion failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires project:admin.")
	case !member:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The project scope exceeds the organization's role.")
	case !deleted:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// The pinned v7 PostgreSQL worker consumes the cleanup task on a switch back.
// Commit the logical deletion and its cleanup request together.
const glitchTipProjectDeletionSQL = `,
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

const glitchTipProjectDeleteSQL = glitchTipProjectAccessSQL + glitchTipProjectDeletionSQL + `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership),
	EXISTS (SELECT 1 FROM membership WHERE permitted),
	EXISTS (SELECT 1 FROM queued)`
