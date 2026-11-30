package portal

import (
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

const lockGlitchTipReleaseForDeletion = glitchTipReleaseAPIVisible + `
, locked AS (
	SELECT r.id, r.organization_id
	FROM releases_release r JOIN visible_release v ON v.id = r.id
	FOR UPDATE OF r
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT id FROM locked), 0), COALESCE((SELECT organization_id FROM locked), 0)
`

func (s *glitchTipV7Store) deleteReleaseAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, slug := glitchTipAPIOrganization(r.PathValue("organization"))
	project, version := r.PathValue("project"), r.PathValue("version")
	if strings.ContainsAny(project, "/\x00") || strings.ContainsRune(version, '/') || !validReleaseMetadata(version) {
		orgID, slug, project, version = 0, "", "", ""
	}
	var authenticated, allowed, hasReleaseOnlyBundles bool
	var releaseID, organizationID int64
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, lockGlitchTipReleaseForDeletion,
			token, glitchTipReleaseScope, orgID, slug, project, version,
		).Scan(&authenticated, &allowed, &releaseID, &organizationID); err != nil || releaseID == 0 {
			return err
		}

		// An artifact needs a release or its own debug ID in the pinned schema.
		// Preserve bundles for which detaching the release would violate that contract.
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM sourcecode_debugsymbolbundle
				WHERE release_id = $1 AND debug_id IS NULL
			)`, releaseID).Scan(&hasReleaseOnlyBundles); err != nil || hasReleaseOnlyBundles {
			return err
		}

		var changes pgx.Batch
		changes.Queue(`
			UPDATE issue_events_issueindex SET last_release_id = NULL
			WHERE organization_id = $2 AND last_release_id = $1`, releaseID, organizationID)
		changes.Queue(`
			UPDATE issue_events_issue i
			SET first_release_id = NULLIF(i.first_release_id, $1),
				resolved_in_release_id = NULLIF(i.resolved_in_release_id, $1)
			FROM projects_project p
			WHERE p.id = i.project_id AND p.organization_id = $2
				AND (i.first_release_id = $1 OR i.resolved_in_release_id = $1)`, releaseID, organizationID)
		changes.Queue(`
			UPDATE sourcecode_debugsymbolbundle SET release_id = NULL
			WHERE organization_id = $2 AND release_id = $1`, releaseID, organizationID)
		changes.Queue("DELETE FROM releases_deploy WHERE release_id = $1", releaseID)
		changes.Queue("DELETE FROM releases_releaseproject WHERE release_id = $1", releaseID)
		changes.Queue("DELETE FROM releases_release_projects WHERE release_id = $1", releaseID)
		// The pinned PostgreSQL foreign key clears issueevent.release_id on deletion.
		changes.Queue("DELETE FROM releases_release WHERE id = $1 AND organization_id = $2", releaseID, organizationID)
		return tx.SendBatch(ctx, &changes).Close()
	})
	if err != nil {
		slog.ErrorContext(ctx, "release deletion API database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires project:releases.")
	case releaseID == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case hasReleaseOnlyBundles:
		writeGlitchTipAPIError(w, http.StatusConflict, "The release has artifacts that require it.")
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
