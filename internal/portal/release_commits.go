package portal

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type releaseCommit struct {
	ID          string `json:"id"`
	Message     string `json:"message"`
	AuthorName  string `json:"authorName"`
	AuthorEmail string `json:"authorEmail"`
}

type releaseCommitList struct {
	Count int
	Items []releaseCommit
}

func (list releaseCommitList) JSON() string {
	value, _ := json.MarshalIndent(list.Items, "", "  ")
	return string(value)
}

func scanReleaseCommits(row pgx.Row) (releaseCommitList, error) {
	var result releaseCommitList
	var data json.RawMessage
	err := row.Scan(&result.Count, &data)
	if err == nil {
		err = json.Unmarshal(data, &result.Items)
	}
	if result.Items == nil {
		result.Items = []releaseCommit{}
	}
	return result, err
}

func (s *nativeStore) releaseCommits(ctx context.Context, projectID int64, version string) (releaseCommitList, error) {
	return scanReleaseCommits(s.db.QueryRow(ctx, `
		SELECT r.commit_count, r.commits FROM releases r
		JOIN release_projects rp ON rp.release_id = r.id
		JOIN projects p ON p.id = rp.project_id AND p.organization_id = r.organization_id
		WHERE p.id = $1 AND r.version = $2`, projectID, version))
}

func (s *glitchTipV7Store) releaseCommits(ctx context.Context, projectID int64, version string) (releaseCommitList, error) {
	return scanReleaseCommits(s.db.QueryRow(ctx, `
		SELECT r.commit_count, COALESCE(r.data->'commits', '[]'::jsonb) FROM releases_release r
		JOIN releases_release_projects rp ON rp.release_id = r.id
		JOIN projects_project p ON p.id = rp.project_id AND p.organization_id = r.organization_id
		WHERE p.id = $1 AND r.version = $2`, projectID, version))
}

func (s *nativeStore) setReleaseCommits(ctx context.Context, projectID int64, version string, list releaseCommitList) error {
	var id int64
	return s.db.QueryRow(ctx, `
		UPDATE releases r SET commits = $3, commit_count = $4
		FROM release_projects rp JOIN projects p ON p.id = rp.project_id
		WHERE r.id = rp.release_id AND r.organization_id = p.organization_id
			AND p.id = $1 AND r.version = $2 RETURNING r.id`,
		projectID, version, list.Items, list.Count).Scan(&id)
}

func (s *glitchTipV7Store) setReleaseCommits(ctx context.Context, projectID int64, version string, list releaseCommitList) error {
	var id int64
	return s.db.QueryRow(ctx, `
		UPDATE releases_release r SET data = jsonb_set(r.data, '{commits}', $4, true), commit_count = $5
		FROM releases_release_projects rp WHERE r.id = rp.release_id AND rp.project_id = $1
			AND r.version = $3 AND EXISTS (
				SELECT 1 `+glitchTipProjectMemberScope+` AND p.organization_id = r.organization_id
			) RETURNING r.id`,
		projectID, s.operatorEmail, version, list.Items, list.Count).Scan(&id)
}

func (p *portal) setReleaseCommits(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid release commits form", http.StatusBadRequest)
		return
	}
	version := r.PostForm.Get("version")
	if strings.TrimSpace(version) == "" || !validReleaseMetadata(version) {
		http.Error(w, "Invalid release version", http.StatusBadRequest)
		return
	}
	var commits []releaseCommit
	if err := json.Unmarshal([]byte(r.PostForm.Get("commits")), &commits); err != nil || commits == nil || len(commits) > 32767 {
		http.Error(w, "Enter a JSON array of commits", http.StatusBadRequest)
		return
	}
	for _, commit := range commits {
		if strings.TrimSpace(commit.ID) == "" || strings.ContainsRune(commit.ID, 0) ||
			strings.ContainsRune(commit.Message, 0) || strings.ContainsRune(commit.AuthorName, 0) ||
			strings.ContainsRune(commit.AuthorEmail, 0) {
			http.Error(w, "Each commit requires an ID and valid text fields", http.StatusBadRequest)
			return
		}
	}
	projectID := positiveID(r.PathValue("project"))
	// The shared release schema retains a bounded list and counts the full input.
	list := releaseCommitList{Count: len(commits), Items: commits[:min(1000, len(commits))]}
	if err := p.projectEditor.setReleaseCommits(r.Context(), projectID, version, list); err != nil {
		readError(w, r, "replace release commits", err)
		return
	}
	http.Redirect(w, r, releaseDetailPath(projectID, version), http.StatusSeeOther)
}
