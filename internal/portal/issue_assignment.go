package portal

import (
	"context"
	"net/http"
	"strconv"
)

type issueTeam struct {
	ID   int64
	Slug string
}

type issuePerson struct {
	ID    int64
	Name  string
	Email string
}

type issueAssignment struct {
	TeamID   int64
	TeamSlug string
	PersonID int64
	Person   string
	Teams    []issueTeam
	People   []issuePerson
}

func (a issueAssignment) Label() string {
	if a.TeamSlug != "" {
		return "#" + a.TeamSlug
	}
	if a.Person != "" {
		return a.Person
	}
	return "Unassigned"
}

func (s *nativeStore) issueAssignment(ctx context.Context, projectID, issueID int64, editable bool) (issueAssignment, error) {
	var item issueAssignment
	err := s.db.QueryRow(ctx, `
		SELECT COALESCE(t.id, 0), COALESCE(t.slug, ''), COALESCE((
			SELECT jsonb_agg(jsonb_build_object('id', choice.id, 'slug', choice.slug) ORDER BY choice.slug)
			FROM teams choice WHERE $3 AND choice.organization_id = p.organization_id
		), '[]'::jsonb)
		FROM issues i JOIN projects p ON p.id = i.project_id
		LEFT JOIN teams t ON t.id = i.assigned_team_id AND t.organization_id = p.organization_id
		WHERE p.id = $1 AND i.id = $2`, projectID, issueID, editable).
		Scan(&item.TeamID, &item.TeamSlug, &item.Teams)
	return item, err
}

func (s *glitchTipV7Store) issueAssignment(ctx context.Context, projectID, issueID int64, editable bool) (issueAssignment, error) {
	var item issueAssignment
	err := s.db.QueryRow(ctx, `
		SELECT COALESCE(t.id, 0), COALESCE(t.slug, ''), COALESCE(u.id, 0),
			COALESCE(NULLIF(u.name, ''), u.email, ''), COALESCE((
				SELECT jsonb_agg(jsonb_build_object('id', choice.id, 'slug', choice.slug) ORDER BY choice.slug)
				FROM teams_team choice WHERE $3 AND choice.organization_id = p.organization_id
			), '[]'::jsonb), COALESCE((
				SELECT jsonb_agg(jsonb_build_object(
					'id', member.id, 'name', COALESCE(NULLIF(member.name, ''), member.email), 'email', member.email
				) ORDER BY member.email, member.id)
				FROM organizations_ext_organizationuser membership
				JOIN users_user member ON member.id = membership.user_id
				WHERE $3 AND membership.organization_id = p.organization_id
			), '[]'::jsonb)
		FROM issue_events_issue i JOIN projects_project p ON p.id = i.project_id
		LEFT JOIN teams_team t ON t.id = i.assigned_to_team_id AND t.organization_id = p.organization_id
		LEFT JOIN organizations_ext_organizationuser m ON m.id = i.assigned_to_org_user_id
			AND m.organization_id = p.organization_id
		LEFT JOIN users_user u ON u.id = m.user_id
		WHERE p.id = $1 AND i.id = $2 AND NOT i.is_deleted AND NOT p.is_deleted`, projectID, issueID, editable).
		Scan(&item.TeamID, &item.TeamSlug, &item.PersonID, &item.Person, &item.Teams, &item.People)
	return item, err
}

func (s *nativeStore) setIssueTeam(ctx context.Context, projectID, issueID, teamID int64) error {
	var id int64
	return s.db.QueryRow(ctx, `
		UPDATE issues i SET assigned_team_id = NULLIF($3::bigint, 0)
		FROM projects p
		WHERE p.id = $1 AND i.project_id = p.id AND i.id = $2
			AND ($3 = 0 OR EXISTS (
				SELECT 1 FROM teams t WHERE t.id = $3 AND t.organization_id = p.organization_id
			))
		RETURNING i.id`, projectID, issueID, teamID).Scan(&id)
}

func (s *glitchTipV7Store) setIssueTeam(ctx context.Context, projectID, issueID, teamID int64) error {
	var id int64
	return s.db.QueryRow(ctx, `
		UPDATE issue_events_issue i SET assigned_to_team_id = NULLIF($4::bigint, 0), assigned_to_org_user_id = NULL
		WHERE i.project_id = $1 AND i.id = $3 AND NOT i.is_deleted
			AND EXISTS (
				SELECT 1 `+glitchTipProjectMemberScope+` AND ($4 = 0 OR EXISTS (
					SELECT 1 FROM teams_team t WHERE t.id = $4 AND t.organization_id = p.organization_id
				))
			)
		RETURNING i.id`, projectID, s.operatorEmail, issueID, teamID).Scan(&id)
}

func (p *portal) setIssueTeam(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil || len(r.PostForm["team_id"]) != 1 {
		http.Error(w, "Select a team or choose Unassigned", http.StatusBadRequest)
		return
	}
	value := r.PostForm.Get("team_id")
	teamID := positiveID(value)
	if value != "unassigned" && teamID == 0 {
		http.Error(w, "Select a valid team", http.StatusBadRequest)
		return
	}
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	if err := p.projectEditor.setIssueTeam(r.Context(), projectID, issueID, teamID); err != nil {
		readError(w, r, "save issue assignment", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10)+"/issues/"+strconv.FormatInt(issueID, 10), http.StatusSeeOther)
}

func (s *glitchTipV7Store) assignIssuePerson(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if err := r.ParseForm(); err != nil || len(r.PostForm["person_id"]) != 1 {
		http.Error(w, "Select a person", http.StatusBadRequest)
		return
	}
	personID := positiveID(r.PostForm.Get("person_id"))
	if personID == 0 {
		http.Error(w, "Select a person", http.StatusBadRequest)
		return
	}
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	var updated int64
	err := s.db.QueryRow(r.Context(), `
		WITH authorized_project AS (
			SELECT p.id, p.organization_id `+glitchTipProjectMemberScope+`
		)
		UPDATE issue_events_issue i
		SET assigned_to_org_user_id = membership.id, assigned_to_team_id = NULL
		FROM authorized_project p
		JOIN organizations_ext_organizationuser membership ON membership.organization_id = p.organization_id
		JOIN users_user member ON member.id = membership.user_id
		WHERE i.project_id = p.id AND i.id = $3 AND NOT i.is_deleted AND member.id = $4
		RETURNING i.id`, projectID, s.operatorEmail, issueID, personID).Scan(&updated)
	if err != nil {
		readError(w, r, "assign issue to a person", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(projectID, 10)+"/issues/"+strconv.FormatInt(issueID, 10), http.StatusSeeOther)
}
