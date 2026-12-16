package portal

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/jackc/pgx/v5"
)

func (p *portal) removeProviderPage(w http.ResponseWriter, r *http.Request) {
	session, ok := p.organizationBrowserSession(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	if r.ParseForm() != nil || r.PostForm.Get("confirm") != "remove" {
		http.Error(w, "Confirm provider removal", http.StatusBadRequest)
		return
	}
	p.removeProvider(w, r, session, "", true)
}

func (p *portal) removeProviderAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if session.accountID <= 0 && token == "" {
		writeAPIError(w, 403, "CSRF check Failed")
		return
	}
	p.removeProvider(w, r, session, token, false)
}

// A provider belongs to one organization. Only the removed link can
// authorize detaching the app from tokens. Keep social accounts intact.
const removeProviderSQL = `WITH removed AS (
 DELETE FROM organizations_ext_organizationsocialapp
 WHERE organization_id=$1 AND social_app_id=$2 RETURNING social_app_id
), detached AS (
 UPDATE socialaccount_socialtoken SET app_id=NULL
 WHERE app_id IN (SELECT social_app_id FROM removed)
)
DELETE FROM socialaccount_socialapp WHERE id IN (SELECT social_app_id FROM removed)`

func (p *portal) removeProvider(w http.ResponseWriter, r *http.Request, session browserSession, token string, form bool) {
	p.changeProvider(w, r, session, token, form, func(tx pgx.Tx, orgID int64, slug string, reject func(int, string)) {
		id, err := strconv.ParseInt(r.PathValue("appID"), 10, 64)
		if err != nil || id <= 0 {
			reject(404, "Provider not found")
			return
		}
		ctx := r.Context()
		result, err := tx.Exec(ctx, removeProviderSQL, orgID, id)
		if err != nil {
			readError(w, r, "remove provider", err)
			return
		}
		if result.RowsAffected() != 1 {
			reject(404, "Provider not found")
			return
		}
		if err := tx.Commit(ctx); err != nil {
			readError(w, r, "commit provider removal", err)
			return
		}
		if form {
			http.Redirect(w, r, "/"+url.PathEscape(slug)+"/settings#providers-heading", http.StatusSeeOther)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
