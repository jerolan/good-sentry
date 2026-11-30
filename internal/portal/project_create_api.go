package portal

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

func (p *portal) createTeamProjectAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	teamSlug := r.PathValue("team")
	if !projectRESTSlugPattern.MatchString(teamSlug) {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}
	input, valid := readProjectAPICreate(readGlitchTipAPIFields(w, r, p.ingestLimits.requestBytes))

	var actorID, teamID, organizationID int64
	var scoped, member, permitted bool
	var document json.RawMessage
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, glitchTipProjectCreateAccessSQL,
			token, glitchTipProjectWriteScopes, orgID, orgSlug, teamSlug,
		).Scan(&actorID, &scoped, &member, &permitted, &teamID, &organizationID)
		if err != nil || teamID == 0 || !valid {
			return err
		}
		id, err := createGlitchTipProjectWithSlug(ctx, tx, organizationID, teamID, input)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, glitchTipProjectCreateDocumentSQL, id, actorID).Scan(&document)
	})
	if err != nil {
		slog.ErrorContext(ctx, "project creation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case actorID == 0:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a project name and valid project metadata.")
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires a project scope.")
	case !member:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !permitted:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The project scope exceeds the organization's role.")
	case teamID == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write(document)
	}
}

const glitchTipProjectCreateAccessSQL = glitchTipOrganizationAccessSQL + `,
team_target AS (
	SELECT t.id, t.organization_id
	FROM membership m
	JOIN teams_team t ON t.organization_id = m.organization_id AND t.slug = $5
	WHERE m.permitted
)
SELECT COALESCE((SELECT user_id FROM credential), 0),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM membership),
	EXISTS (SELECT 1 FROM membership WHERE permitted),
	COALESCE((SELECT id FROM team_target), 0),
	COALESCE((SELECT organization_id FROM team_target), 0)`

const glitchTipProjectCreateDocumentSQL = `
SELECT jsonb_build_object(` + glitchTipProjectFieldsSQL + `,
	'isMember', ` + glitchTipProjectIsMemberSQL + `)
FROM projects_project p
CROSS JOIN (SELECT $2::bigint AS user_id) c
WHERE p.id = $1`

func readProjectAPICreate(fields map[string]json.RawMessage) (projectAPIUpdate, bool) {
	// The reference validates a supplied slug and generates the stored value from the name.
	if raw, supplied := fields["slug"]; supplied {
		var slug *string
		if json.Unmarshal(raw, &slug) != nil || (slug != nil && !validGlitchTipAPIText(*slug, 50)) {
			return projectAPIUpdate{}, false
		}
		delete(fields, "slug")
	}
	return readProjectAPIUpdate(fields)
}

func createGlitchTipProjectWithSlug(ctx context.Context, tx pgx.Tx, organizationID, teamID int64, input projectAPIUpdate) (int64, error) {
	rate := int16(0)
	if input.rate != nil {
		rate = *input.rate
	}
	base := projectSlugFromName(input.name)
	slug, suffix := base, 2
	if base == "" {
		slug, suffix = "-2", 3
	}
	for ; ; suffix++ {
		var id int64
		err := tx.QueryRow(ctx, insertGlitchTipProjectSQL+
			" ON CONFLICT (organization_id, slug) DO NOTHING RETURNING id",
			organizationID, input.name, slug, input.platform, rate,
		).Scan(&id)
		if err == nil {
			return id, addGlitchTipProjectRelations(ctx, tx, teamID, id)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		tail := "-" + strconv.Itoa(suffix)
		slug = base[:min(len(base), 50-len(tail))] + tail
	}
}
