package portal

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

type projectTeamLink struct {
	ID     int64
	Slug   string
	Linked bool
}

type projectTeamLinksView struct {
	Project   project
	Linked    []projectTeamLink
	Available []projectTeamLink
	CanLink   bool
}

func (p *portal) projectTeamsPage(w http.ResponseWriter, r *http.Request) {
	view, ok := p.loadProjectTeamLinks(w, r)
	if !ok {
		return
	}
	if r.Method == http.MethodPost {
		if !view.CanLink {
			http.Error(w, "Managers and owners can link a team", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if err := r.ParseForm(); err != nil || len(r.PostForm["team_id"]) != 1 {
			http.Error(w, "Select a team", http.StatusBadRequest)
			return
		}
		teamID := positiveID(r.PostForm.Get("team_id"))
		if teamID == 0 {
			http.Error(w, "Select a team", http.StatusBadRequest)
			return
		}
		if err := p.projectEditor.linkProjectTeam(r.Context(), view.Project.ID, teamID); err != nil {
			readError(w, r, "link project team", err)
			return
		}
		http.Redirect(w, r, "/projects/"+strconv.FormatInt(view.Project.ID, 10)+"/teams", http.StatusSeeOther)
		return
	}

	render(w, "projectTeams", view)
}

func (p *portal) unlinkProjectTeamPage(w http.ResponseWriter, r *http.Request) {
	view, ok := p.loadProjectTeamLinks(w, r)
	if !ok {
		return
	}
	if !view.CanLink {
		http.Error(w, "Managers and owners can unlink a team", http.StatusForbidden)
		return
	}
	teamID := positiveID(r.PathValue("team"))
	index := slices.IndexFunc(view.Linked, func(team projectTeamLink) bool { return team.ID == teamID })
	if index < 0 {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		render(w, "unlinkProjectTeam", struct {
			Project project
			Team    projectTeamLink
		}{view.Project, view.Linked[index]})
		return
	}
	if err := p.projectEditor.unlinkProjectTeam(r.Context(), view.Project.ID, teamID); err != nil {
		readError(w, r, "unlink project team", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(view.Project.ID, 10)+"/teams", http.StatusSeeOther)
}

func (p *portal) loadProjectTeamLinks(w http.ResponseWriter, r *http.Request) (projectTeamLinksView, bool) {
	if currentAccountID(r.Context()) != 0 {
		http.Error(w, "This account has read access", http.StatusForbidden)
		return projectTeamLinksView{}, false
	}
	ctx := r.Context()
	id := positiveID(r.PathValue("project"))
	selected, err := p.project(ctx, id)
	if err != nil {
		readError(w, r, "read project", err)
		return projectTeamLinksView{}, false
	}
	allowed, err := p.projectEditor.canEditProject(ctx, id)
	if err != nil {
		readError(w, r, "check project edit permissions", err)
		return projectTeamLinksView{}, false
	}
	if !allowed {
		http.Error(w, "You do not have permission to view project teams", http.StatusForbidden)
		return projectTeamLinksView{}, false
	}
	links, canLink, err := p.projectEditor.projectTeamLinks(ctx, id)
	if err != nil {
		readError(w, r, "read project teams", err)
		return projectTeamLinksView{}, false
	}
	view := projectTeamLinksView{Project: selected, CanLink: canLink}
	for _, link := range links {
		if link.Linked {
			view.Linked = append(view.Linked, link)
		} else if canLink {
			view.Available = append(view.Available, link)
		}
	}
	return view, true
}

func (s *nativeStore) projectTeamLinks(ctx context.Context, projectID int64) ([]projectTeamLink, bool, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id, t.slug, EXISTS (
			SELECT 1 FROM project_teams tp WHERE tp.project_id = p.id AND tp.team_id = t.id
		)
		FROM projects p JOIN teams t ON t.organization_id = p.organization_id
		WHERE p.id = $1 ORDER BY t.slug, t.id`, projectID)
	if err != nil {
		return nil, false, err
	}
	links, err := pgx.CollectRows(rows, pgx.RowToStructByPos[projectTeamLink])
	return links, true, err
}

const nativePortalTeamTargetSQL = `
	WITH target AS (
		SELECT p.id AS project_id, t.id AS team_id FROM projects p
		JOIN teams t ON t.organization_id = p.organization_id AND t.id = $2
		WHERE p.id = $1
	)`

func (s *nativeStore) linkProjectTeam(ctx context.Context, projectID, teamID int64) error {
	var found int64
	return s.db.QueryRow(ctx, nativePortalTeamTargetSQL+`,
		linked AS (
			INSERT INTO project_teams (project_id, team_id)
			SELECT project_id, team_id FROM target
			ON CONFLICT (project_id, team_id) DO NOTHING
		)
		SELECT project_id FROM target`, projectID, teamID).Scan(&found)
}

func (s *nativeStore) unlinkProjectTeam(ctx context.Context, projectID, teamID int64) error {
	var found int64
	return s.db.QueryRow(ctx, nativePortalTeamTargetSQL+`
		DELETE FROM project_teams tp USING target
		WHERE tp.project_id = target.project_id AND tp.team_id = target.team_id
		RETURNING tp.team_id`, projectID, teamID).Scan(&found)
}

const glitchTipPortalTeamLinkScope = glitchTipProjectEditScope + " AND m.role IN (2, 3)"

func (s *glitchTipV7Store) projectTeamLinks(ctx context.Context, projectID int64) ([]projectTeamLink, bool, error) {
	var links []projectTeamLink
	var canLink bool
	err := s.db.QueryRow(ctx, `
		SELECT COALESCE((
			SELECT jsonb_agg(jsonb_build_object(
				'id', t.id, 'slug', t.slug, 'linked', EXISTS (
					SELECT 1 FROM teams_team_projects tp WHERE tp.project_id = p.id AND tp.team_id = t.id
				)
			) ORDER BY t.slug, t.id)
			FROM teams_team t WHERE t.organization_id = p.organization_id
		), '[]'::jsonb), EXISTS (`+glitchTipPortalTeamLinkScope+`)
		FROM projects_project p
		WHERE p.id = $1 AND NOT p.is_deleted AND EXISTS (`+glitchTipProjectEditScope+`)`,
		projectID, s.operatorEmail).Scan(&links, &canLink)
	return links, canLink, err
}

const glitchTipPortalTeamTargetSQL = `
	WITH target AS (
		SELECT p.id AS project_id, t.id AS team_id FROM projects_project p
		JOIN teams_team t ON t.organization_id = p.organization_id AND t.id = $3
		WHERE p.id = $1 AND NOT p.is_deleted AND EXISTS (` + glitchTipPortalTeamLinkScope + `)
		FOR SHARE OF p
	)`

func (s *glitchTipV7Store) linkProjectTeam(ctx context.Context, projectID, teamID int64) error {
	var found int64
	return s.db.QueryRow(ctx, glitchTipPortalTeamTargetSQL+`,
		linked AS (
			INSERT INTO teams_team_projects (team_id, project_id)
			SELECT team_id, project_id FROM target
			ON CONFLICT (team_id, project_id) DO NOTHING
		)
		SELECT project_id FROM target`, projectID, s.operatorEmail, teamID).Scan(&found)
}

func (s *glitchTipV7Store) unlinkProjectTeam(ctx context.Context, projectID, teamID int64) error {
	var found int64
	return s.db.QueryRow(ctx, glitchTipPortalTeamTargetSQL+`
		DELETE FROM teams_team_projects tp USING target
		WHERE tp.project_id = target.project_id AND tp.team_id = target.team_id
		RETURNING tp.team_id`, projectID, s.operatorEmail, teamID).Scan(&found)
}
