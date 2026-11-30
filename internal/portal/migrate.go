package portal

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var initialSchema string

// Migrate applies the embedded PostgreSQL schema once per database.
func Migrate(ctx context.Context, db *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// Serialize concurrent invocations before creating the migration table.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(7835462401)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "CREATE TABLE IF NOT EXISTS goodsentry_migrations (version integer PRIMARY KEY)"); err != nil {
			return err
		}
		for _, migration := range []struct {
			version int
			sql     string
		}{
			{1, initialSchema}, {2, "ALTER TABLE projects ADD COLUMN webhook_url text NOT NULL DEFAULT ''"},
			{3, "ALTER TABLE events ADD COLUMN csp_report jsonb"},
			{4, "ALTER TABLE events ADD COLUMN event_details jsonb"},
			{5, `
				CREATE TABLE user_reports (
					project_id bigint NOT NULL REFERENCES projects (id),
					event_id text NOT NULL,
					issue_id bigint,
					name text NOT NULL,
					email text NOT NULL,
					comments text NOT NULL,
					created_at timestamptz NOT NULL DEFAULT now(),
					PRIMARY KEY (project_id, event_id),
					FOREIGN KEY (project_id, issue_id) REFERENCES issues (project_id, id)
				);
				CREATE INDEX user_reports_issue ON user_reports (project_id, issue_id, created_at DESC);
			`},
			{6, `
				CREATE TABLE organizations (
					id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					name text NOT NULL,
					slug text NOT NULL UNIQUE
				);
				CREATE TABLE teams (
					id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					organization_id bigint NOT NULL REFERENCES organizations (id),
					slug text NOT NULL,
					UNIQUE (organization_id, slug)
				);
				INSERT INTO organizations (name, slug) VALUES ('Workspace', 'workspace');
				INSERT INTO teams (organization_id, slug) VALUES (1, 'default');
				ALTER TABLE projects
					ADD COLUMN organization_id bigint NOT NULL DEFAULT 1 REFERENCES organizations (id),
					ADD COLUMN slug text NOT NULL DEFAULT '',
					ADD COLUMN platform text NOT NULL DEFAULT '';
				CREATE UNIQUE INDEX projects_organization_slug ON projects (organization_id, slug) WHERE slug <> '';
				CREATE TABLE project_teams (
					project_id bigint NOT NULL REFERENCES projects (id),
					team_id bigint NOT NULL REFERENCES teams (id),
					PRIMARY KEY (project_id, team_id)
				);
				INSERT INTO project_teams (project_id, team_id) SELECT id, 1 FROM projects;
			`},
			{7, `
				CREATE TABLE project_keys (
					id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					project_id bigint NOT NULL REFERENCES projects (id),
					public_key text NOT NULL UNIQUE,
					name text NOT NULL DEFAULT '',
					revoked_at timestamptz
				);
				CREATE INDEX active_project_keys ON project_keys (project_id, id) WHERE revoked_at IS NULL;
				INSERT INTO project_keys (project_id, public_key) SELECT id, ingest_key FROM projects;
				ALTER TABLE projects ALTER COLUMN ingest_key DROP NOT NULL;

				-- The previous server may still create a project during pre-deploy.
				CREATE FUNCTION register_initial_project_key() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN
					INSERT INTO project_keys (project_id, public_key) VALUES (NEW.id, NEW.ingest_key);
					RETURN NEW;
				END
				$$;
				CREATE TRIGGER register_initial_project_key AFTER INSERT ON projects
				FOR EACH ROW EXECUTE FUNCTION register_initial_project_key();
			`},
			{8, `
				CREATE TABLE project_environments (
					id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					project_id bigint NOT NULL REFERENCES projects (id),
					name text NOT NULL,
					is_hidden boolean NOT NULL DEFAULT false,
					UNIQUE (project_id, name)
				);
				ALTER TABLE events ADD COLUMN environment text NOT NULL DEFAULT '';
			`},
			{9, `
				ALTER TABLE issues ADD COLUMN status smallint NOT NULL DEFAULT 0 CHECK (status IN (0, 1, 2));

				-- Also reopen issues when the preceding server is still handling an event.
				CREATE FUNCTION reopen_resolved_issue() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN
					UPDATE issues SET status = 0
					WHERE project_id = NEW.project_id AND id = NEW.issue_id AND status = 1;
					RETURN NEW;
				END
				$$;
				CREATE TRIGGER reopen_resolved_issue AFTER INSERT ON events
				FOR EACH ROW EXECUTE FUNCTION reopen_resolved_issue();
			`},
			{10, `
				CREATE TABLE releases (
					id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					organization_id bigint NOT NULL REFERENCES organizations (id),
					version text NOT NULL,
					created_at timestamptz NOT NULL DEFAULT now(),
					UNIQUE (organization_id, version)
				);
				CREATE TABLE release_projects (
					project_id bigint NOT NULL REFERENCES projects (id),
					release_id bigint NOT NULL REFERENCES releases (id),
					PRIMARY KEY (project_id, release_id)
				);
				ALTER TABLE events ADD COLUMN release_id bigint REFERENCES releases (id);
			`},
			{11, `
				ALTER TABLE releases ADD COLUMN ref text NOT NULL DEFAULT '',
					ADD COLUMN released_at timestamptz;
			`},
			{12, `
				CREATE TABLE release_deploys (
					id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					release_id bigint NOT NULL REFERENCES releases (id),
					environment text NOT NULL,
					url text NOT NULL DEFAULT '',
					started_at timestamptz,
					finished_at timestamptz,
					created_at timestamptz NOT NULL DEFAULT now()
				);
				CREATE INDEX release_deploys_release ON release_deploys (release_id, created_at DESC, id DESC);
			`},
			{13, `
				ALTER TABLE releases ADD COLUMN commits jsonb NOT NULL DEFAULT '[]'::jsonb,
					ADD COLUMN commit_count integer NOT NULL DEFAULT 0;
			`},
			{14, `
				CREATE TABLE repositories (
					id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					organization_id bigint NOT NULL REFERENCES organizations (id),
					name text NOT NULL,
					url text NOT NULL DEFAULT '',
					provider jsonb NOT NULL DEFAULT '{}'::jsonb,
					status text NOT NULL DEFAULT 'active',
					UNIQUE (organization_id, name)
				);
				ALTER TABLE releases ADD COLUMN repository_id bigint REFERENCES repositories (id);
			`},
			{15, `
				ALTER TABLE issues ADD COLUMN assigned_team_id bigint REFERENCES teams (id) ON DELETE SET NULL;
			`},
			{16, `
				ALTER TABLE issues ADD COLUMN resolved_in_release_id bigint REFERENCES releases (id) ON DELETE SET NULL;

				CREATE OR REPLACE FUNCTION reopen_resolved_issue() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN
					UPDATE issues SET status = 0, resolved_in_release_id = NULL
					WHERE project_id = NEW.project_id AND id = NEW.issue_id AND status = 1
						AND (resolved_in_release_id IS NULL OR
							(NEW.release_id IS NOT NULL AND NEW.release_id <> resolved_in_release_id));
					RETURN NEW;
				END
				$$;

				CREATE FUNCTION clear_issue_resolution_release() RETURNS trigger LANGUAGE plpgsql AS $$
				BEGIN
					NEW.resolved_in_release_id := NULL;
					RETURN NEW;
				END
				$$;
				CREATE TRIGGER clear_issue_resolution_release BEFORE UPDATE OF status ON issues
				FOR EACH ROW WHEN (NEW.status <> 1 AND NEW.resolved_in_release_id IS NOT NULL)
				EXECUTE FUNCTION clear_issue_resolution_release();
			`},
			{17, `
				CREATE TABLE issue_comments (
					id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
					issue_id bigint NOT NULL REFERENCES issues (id) ON DELETE CASCADE,
					author text NOT NULL,
					body text NOT NULL,
					created_at timestamptz NOT NULL DEFAULT now()
				);
				CREATE INDEX issue_comments_by_issue ON issue_comments (issue_id, created_at DESC, id DESC);
			`},
			{18, `
				ALTER TABLE events ADD COLUMN tags jsonb NOT NULL DEFAULT '{}'::jsonb;
			`},
		} {
			var version int
			err := tx.QueryRow(ctx, "SELECT version FROM goodsentry_migrations WHERE version = $1", migration.version).Scan(&version)
			if err == nil {
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if _, err := tx.Exec(ctx, migration.sql); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "INSERT INTO goodsentry_migrations (version) VALUES ($1)", migration.version); err != nil {
				return err
			}
		}
		return nil
	})
}

// CheckSchema reports whether the serve command can use the migrated schema.
func CheckSchema(ctx context.Context, db *pgxpool.Pool) error {
	var version int
	return db.QueryRow(ctx, "SELECT version FROM goodsentry_migrations WHERE version = 18").Scan(&version)
}
