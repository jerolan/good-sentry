package portal

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const glitchTipReleaseRegistrationScope = glitchTipAPICredential + `
, visible_org AS (
	SELECT o.id FROM organizations_ext_organization o
	WHERE NOT o.is_deleted
		AND (($3 <> 0 AND o.id = $3) OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
		AND EXISTS (
			SELECT 1 FROM credential c JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
			WHERE c.allowed AND m.organization_id = o.id AND m.role IN (0, 1, 2, 3)
		)
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT id FROM visible_org), 0),
	ARRAY(
		SELECT p.id FROM projects_project p JOIN visible_org o ON o.id = p.organization_id
		WHERE NOT p.is_deleted
			AND (($5 <> '' AND p.slug = $5) OR ($5 = '' AND p.slug::text = ANY($6::text[])))
		ORDER BY p.id
	)
`

var errReleaseRegistrationScopeChanged = errors.New("release registration scope changed")

func (s *glitchTipV7Store) registerReleaseAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	project := r.PathValue("project")
	if strings.ContainsAny(project, "/\x00") {
		orgID, orgSlug, project = 0, "", ""
	}
	fields := readGlitchTipAPIFields(w, r, 64<<10)
	metadata, valid := parseReleaseAPIUpdate(fields)
	var version *string
	valid = valid && json.Unmarshal(fields["version"], &version) == nil &&
		version != nil && validReleaseMetadata(*version)
	var requestedProjects []string
	if project == "" {
		var slugs []*string
		valid = valid && json.Unmarshal(fields["projects"], &slugs) == nil && slugs != nil
		for _, slug := range slugs {
			if slug == nil || strings.ContainsRune(*slug, 0) {
				valid = false
				requestedProjects = nil
				break
			}
			requestedProjects = append(requestedProjects, *slug)
		}
	}

	var authenticated, allowed bool
	var target int64
	var projects []int64
	var document json.RawMessage
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, glitchTipReleaseRegistrationScope,
			token, glitchTipReleaseScope, orgID, orgSlug, project, requestedProjects,
		).Scan(&authenticated, &allowed, &target, &projects); err != nil {
			return err
		}
		if !authenticated || !allowed || !valid || target == 0 || len(projects) == 0 {
			return nil
		}
		id, err := ensureGlitchTipRelease(ctx, tx, target, *version, metadata.Ref, metadata.ReleasedAt, time.Now().UTC())
		if err != nil {
			return err
		}
		if err := linkGlitchTipReleaseProjects(ctx, tx, id, projects); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, glitchTipReleaseAPIRead,
			token, glitchTipReleaseScope, target, "", project, *version,
		).Scan(&authenticated, &allowed, &document); err != nil {
			return err
		}
		if len(document) == 0 {
			target = 0
			return errReleaseRegistrationScopeChanged
		}
		return nil
	})
	if err != nil && !errors.Is(err, errReleaseRegistrationScopeChanged) {
		slog.ErrorContext(ctx, "release registration API database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a release version, optional metadata, and organization projects.")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires project:releases.")
	case target == 0 || (project != "" && len(projects) == 0):
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case len(projects) == 0:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Specify at least one project in the organization.")
	default:
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(document)
	}
}
