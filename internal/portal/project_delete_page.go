package portal

import (
	"context"
	"net/http"
)

func (p *portal) projectDeletePage(w http.ResponseWriter, r *http.Request) {
	selected, ok := p.loadEditableProject(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodPost {
		render(w, "deleteProject", selected)
		return
	}
	if err := p.sharedAccounts.deleteProject(r.Context(), selected.ID); err != nil {
		readError(w, r, "delete project", err)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *glitchTipV7Store) deleteProject(ctx context.Context, projectID int64) error {
	var queued int
	return s.db.QueryRow(ctx, glitchTipPortalProjectDeleteSQL, projectID, s.operatorEmail).Scan(&queued)
}

const glitchTipPortalProjectDeleteSQL = `
WITH reachable_project AS (
	SELECT p.id FROM projects_project p
	WHERE p.id = $1 AND NOT p.is_deleted AND EXISTS (` + glitchTipProjectEditScope + `)
)
` + glitchTipProjectDeletionSQL + "SELECT 1 FROM queued"
