package portal

import (
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
)

// Bit 3 of the pinned GlitchTip v7 APIToken.scopes field grants project:releases.
const glitchTipReleaseReadScope = 1 << 3

func (s *glitchTipV7Store) releaseDetailAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	authorization := strings.Fields(r.Header.Get("Authorization"))
	if len(authorization) != 2 || !strings.EqualFold(authorization[0], "Bearer") ||
		len(authorization[1]) != 64 {
		writeReleaseAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	token := authorization[1]
	if _, err := hex.DecodeString(token); err != nil {
		writeReleaseAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := releaseAPIOrganization(r.PathValue("organization"))
	projectSlug, version := r.PathValue("project"), r.PathValue("version")
	if strings.ContainsAny(projectSlug, "/\x00") || strings.ContainsAny(version, "/\x00") || !validReleaseMetadata(version) {
		orgID, orgSlug = 0, ""
	}
	var authenticated, allowed bool
	var document json.RawMessage
	err := s.db.QueryRow(r.Context(), `
		WITH credential AS (
			SELECT t.user_id, (t.scopes & $2::bigint) <> 0 AS allowed
			FROM api_tokens_apitoken t JOIN users_user u ON u.id = t.user_id
			WHERE t.token = $1 AND u.is_active
		),
		release AS (
			SELECT r.* FROM releases_release r
			JOIN organizations_ext_organization o ON o.id = r.organization_id
			WHERE NOT o.is_deleted AND r.version = $6
				AND (o.id = $3 OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
				AND EXISTS (
					SELECT 1 FROM credential c
					JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
					WHERE c.allowed AND m.organization_id = o.id AND m.role IN (0, 1, 2, 3)
				)
				AND ($5 = '' OR EXISTS (
					SELECT 1 FROM releases_release_projects rp
					JOIN projects_project p ON p.id = rp.project_id AND p.organization_id = o.id
					WHERE rp.release_id = r.id AND p.slug = $5 AND NOT p.is_deleted
				))
		)
		SELECT EXISTS (SELECT 1 FROM credential),
			EXISTS (SELECT 1 FROM credential WHERE allowed),
			(
				SELECT jsonb_build_object(
					'version', r.version, 'shortVersion', r.version, 'ref', r.ref, 'url', r.url,
					'dateCreated', r.created, 'dateReleased', r.released, 'data', r.data,
					'commitCount', r.commit_count, 'deployCount', r.deploy_count,
					'repository', CASE WHEN src.id IS NOT NULL THEN jsonb_build_object('id', src.id::text, 'name', src.name) END,
					'projects', COALESCE((
						SELECT jsonb_agg(jsonb_build_object('name', p.name, 'slug', p.slug) ORDER BY p.id)
						FROM releases_release_projects rp
						JOIN projects_project p ON p.id = rp.project_id AND p.organization_id = r.organization_id
						WHERE rp.release_id = r.id AND NOT p.is_deleted
					), '[]'::jsonb)
				)
				FROM release r
				LEFT JOIN sourcecode_repository src ON src.id = r.repository_id AND src.organization_id = r.organization_id
			)`, token, glitchTipReleaseReadScope, orgID, orgSlug, projectSlug, version).Scan(&authenticated, &allowed, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "release API database read failed")
		writeReleaseAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeReleaseAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeReleaseAPIError(w, http.StatusForbidden, "The API token requires project:releases.")
	case len(document) == 0:
		writeReleaseAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_, _ = w.Write(document)
	}
}

func releaseAPIOrganization(segment string) (int, string) {
	if segment == "" || strings.ContainsAny(segment, "/\x00") {
		return 0, ""
	}
	if strings.Trim(segment, "0123456789") != "" {
		return 0, segment
	}
	id, err := strconv.ParseInt(segment, 10, 32)
	if err != nil || id < 1 || segment[0] == '0' {
		return 0, ""
	}
	return int(id), ""
}

func writeReleaseAPIError(w http.ResponseWriter, status int, detail string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"detail": detail})
}
