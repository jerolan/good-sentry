package portal

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

type issueOrganization struct {
	Slug string
	Name string
}

type issueLocation struct {
	ProjectID int64
	IssueID   int64
}

var issueShortIDPattern = regexp.MustCompile(`^([A-Za-z0-9_-]{1,50})-([0-9A-Va-v]{1,13})$`)

func parseGlitchTipIssueShortID(value string) (string, *int32) {
	match := issueShortIDPattern.FindStringSubmatch(strings.TrimSpace(value))
	if len(match) == 0 || len(match[2]) > 7 {
		return "", nil
	}
	parsed, err := strconv.ParseInt(match[2], 32, 32)
	if err != nil {
		return "", nil
	}
	number := int32(parsed)
	return strings.ToLower(match[1]), &number
}

func displayShortID(selected project, number int64) string {
	if number < 0 {
		return ""
	}
	slug := selected.Slug
	if slug == "" {
		// Older native projects have no slug. This prefix is reserved by the project form.
		slug = "_project-" + strconv.FormatInt(selected.ID, 10)
	}
	return strings.ToUpper(slug + "-" + strconv.FormatInt(number, 32))
}

func (s *nativeStore) issueOrganizations(ctx context.Context) ([]issueOrganization, error) {
	rows, err := s.db.Query(ctx, "SELECT slug, name FROM organizations ORDER BY name, slug")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[issueOrganization])
}

func (s *glitchTipV7Store) issueOrganizations(ctx context.Context) ([]issueOrganization, error) {
	rows, err := s.db.Query(ctx, `
		SELECT o.slug, o.name FROM organizations_ext_organization o
		WHERE NOT o.is_deleted AND ($1::bigint = 0 OR EXISTS (
			SELECT 1 FROM organizations_ext_organizationuser m
			WHERE m.organization_id = o.id AND m.user_id = $1
		)) ORDER BY o.name, o.slug`, currentAccountID(ctx))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[issueOrganization])
}

func (s *nativeStore) lookupIssue(ctx context.Context, organization, slug string, number int64) (issueLocation, error) {
	var location issueLocation
	err := s.db.QueryRow(ctx, `
		SELECT p.id, i.id FROM issues i
		JOIN projects p ON p.id = i.project_id
		JOIN organizations o ON o.id = p.organization_id
		WHERE o.slug = $1 AND i.id = $3 AND (
			p.slug = $2 OR (p.slug = '' AND '_project-' || p.id::text = $2)
		)`, organization, slug, number).Scan(&location.ProjectID, &location.IssueID)
	return location, err
}

func (s *glitchTipV7Store) lookupIssue(ctx context.Context, organization, slug string, number int64) (issueLocation, error) {
	var location issueLocation
	err := s.db.QueryRow(ctx, `
		SELECT p.id, i.id FROM issue_events_issue i
		JOIN projects_project p ON p.id = i.project_id
		JOIN organizations_ext_organization o ON o.id = p.organization_id
		WHERE o.slug = $1 AND p.slug = $2 AND i.short_id = $3::bigint
		  AND NOT o.is_deleted AND NOT p.is_deleted AND NOT i.is_deleted AND ($4::bigint = 0 OR EXISTS (
			SELECT 1 FROM organizations_ext_organizationuser m
			WHERE m.organization_id = o.id AND m.user_id = $4
		))`, organization, slug, number, currentAccountID(ctx)).Scan(&location.ProjectID, &location.IssueID)
	return location, err
}

func (p *portal) lookupShortID(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	organization := strings.TrimSpace(query.Get("organization"))
	match := issueShortIDPattern.FindStringSubmatch(strings.TrimSpace(query.Get("short_id")))
	if organization == "" || strings.ContainsRune(organization, 0) || len(match) == 0 {
		http.NotFound(w, r)
		return
	}
	number, err := strconv.ParseInt(match[2], 32, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	location, err := p.lookupIssue(r.Context(), organization, strings.ToLower(match[1]), number)
	if err != nil {
		readError(w, r, "look up issue", err)
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(location.ProjectID, 10)+"/issues/"+strconv.FormatInt(location.IssueID, 10), http.StatusSeeOther)
}
