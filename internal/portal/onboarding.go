package portal

import (
	"context"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

type projectManager interface {
	projectTeams(context.Context) ([]projectTeam, error)
	createProject(context.Context, projectInput) (int64, error)
}

type projectTeam struct {
	ID           int64
	Organization string
	Slug         string
}

type projectInput struct {
	TeamID   int64
	Name     string
	Slug     string
	Platform string
}

var errSharedProjectName = errors.New("GlitchTip project names must contain at most 64 characters")
var errSelectTeam = errors.New("Select a team")

var projectSlugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,49}$`)

func newProjectSlug(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(c rune) bool {
		return (c < 'a' || c > 'z') && (c < '0' || c > '9')
	})
	prefix := strings.Join(words, "-")
	if len(prefix) > 40 {
		prefix = strings.TrimRight(prefix[:40], "-")
	}
	if prefix == "" {
		prefix = "project"
	}
	return prefix + "-" + hex.EncodeToString(randomBytes(4))
}

func (s *nativeStore) projectTeams(ctx context.Context) ([]projectTeam, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.id, o.name, t.slug FROM teams t JOIN organizations o ON o.id = t.organization_id
		ORDER BY o.name, t.slug, t.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectTeam])
}

func (s *nativeStore) createProject(ctx context.Context, input projectInput) (int64, error) {
	if input.TeamID == 0 {
		input.TeamID = 1 // Existing callers create projects in the default team.
	}
	key := hex.EncodeToString(randomBytes(16))
	var projectID int64
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO projects (name, ingest_key, organization_id, slug, platform)
			SELECT $1, $2, organization_id, $4, $5 FROM teams WHERE id = $3
			RETURNING id`, input.Name, key, input.TeamID, input.Slug, input.Platform).Scan(&projectID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO project_teams (project_id, team_id) VALUES ($1, $2)", projectID, input.TeamID)
		return err
	})
	return projectID, err
}

// The configured account authorizes writes in shared mode. The existing Basic
// operator password remains the credential for this portal.
const glitchTipProjectTeamScope = `
	FROM teams_team t
	JOIN organizations_ext_organization o ON o.id = t.organization_id
	JOIN organizations_ext_organizationuser m ON m.organization_id = o.id
	JOIN users_user u ON u.id = m.user_id
	WHERE u.email = $1 AND u.is_active AND NOT o.is_deleted AND (
		m.role IN (2, 3) OR (m.role = 1 AND EXISTS (
			SELECT 1 FROM teams_team_members tm WHERE tm.team_id = t.id AND tm.organizationuser_id = m.id
		))
	)`

func (s *glitchTipV7Store) projectTeams(ctx context.Context) ([]projectTeam, error) {
	rows, err := s.db.Query(ctx, `SELECT t.id, o.name, t.slug `+glitchTipProjectTeamScope+
		` ORDER BY o.name, t.slug, t.id`, s.operatorEmail)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[projectTeam])
}

func (s *glitchTipV7Store) createProject(ctx context.Context, input projectInput) (int64, error) {
	if input.TeamID == 0 {
		return 0, errSelectTeam
	}
	if utf8.RuneCountInString(input.Name) > 64 {
		return 0, errSharedProjectName
	}
	var platform *string
	if input.Platform != "" {
		platform = &input.Platform
	}
	var projectID int64
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var organizationID int64
		err := tx.QueryRow(ctx, `SELECT o.id `+glitchTipProjectTeamScope+` AND t.id = $2`,
			s.operatorEmail, input.TeamID).Scan(&organizationID)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, insertGlitchTipProjectSQL+" RETURNING id",
			organizationID, input.Name, input.Slug, platform, 0).Scan(&projectID)
		if err != nil {
			return err
		}
		return addGlitchTipProjectRelations(ctx, tx, input.TeamID, projectID)
	})
	return projectID, err
}

const insertGlitchTipProjectSQL = `
	INSERT INTO projects_project (organization_id, name, slug, platform,
		created, scrub_ip_addresses, is_deleted, event_throttle_rate)
	VALUES ($1, $2, $3, $4, CURRENT_TIMESTAMP, true, false, $5)`

func addGlitchTipProjectRelations(ctx context.Context, tx pgx.Tx, teamID, projectID int64) error {
	if _, err := tx.Exec(ctx, "INSERT INTO teams_team_projects (team_id, project_id) VALUES ($1, $2)", teamID, projectID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO projects_projectkey (project_id, public_key, name, created, is_active)
		VALUES ($1, $2::text::uuid, '', CURRENT_TIMESTAMP, true)`, projectID, randomEventID())
	return err
}
