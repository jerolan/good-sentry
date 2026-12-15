package portal

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Use the same account and organization scope for the chooser and submission.
const writableProjectTeamsSQL = sharedAccountSessionSQL + `
 SELECT t.id, o.name, t.slug, o.id AS organization_id
 FROM current_account a
 JOIN organizations_ext_organizationuser m ON m.user_id = a.id
 JOIN organizations_ext_organization o ON o.id = m.organization_id
 JOIN teams_team t ON t.organization_id = o.id
 WHERE o.slug = $3 AND NOT o.is_deleted AND m.role IN (1, 2, 3)`

func (p *portal) organizationProjectTeams(ctx context.Context, session browserSession, slug string) ([]projectTeam, error) {
	rows, err := p.db.Query(ctx, "SELECT id, name, slug FROM ("+writableProjectTeamsSQL+") teams ORDER BY slug, id",
		session.accountID, session.passwordVersion[:], slug)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectTeam])
}

func (p *portal) createOrganizationProject(w http.ResponseWriter, r *http.Request) {
	session, allowed := p.organizationBrowserSession(w, r)
	if !allowed {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid project form", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.PostForm.Get("name"))
	platform := strings.TrimSpace(r.PostForm.Get("platform"))
	teamID := positiveID(r.PostForm.Get("team_id"))
	if teamID == 0 || name == "" || !utf8.ValidString(name) || !validAPIText(name, 64) || !utf8.ValidString(platform) || !validAPIText(platform, 64) {
		http.Error(w, "Select a team and enter a project name. Names and platforms can contain up to 64 characters.", http.StatusUnprocessableEntity)
		return
	}
	input := projectAPIUpdate{name: name}
	if platform != "" {
		input.platform = &platform
	}
	ctx := r.Context()
	var id int64
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var orgID int64
		err := tx.QueryRow(ctx, "SELECT organization_id FROM ("+writableProjectTeamsSQL+" AND t.id = $4 FOR SHARE OF m, o, t) teams",
			session.accountID, session.passwordVersion[:], r.PathValue("organization"), teamID).Scan(&orgID)
		if err != nil {
			return err
		}
		id, err = createProjectWithSlug(ctx, tx, orgID, teamID, input)
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		http.NotFound(w, r)
	case err != nil:
		readError(w, r, "create organization project", err)
	default:
		http.Redirect(w, r, "/projects/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
	}
}
