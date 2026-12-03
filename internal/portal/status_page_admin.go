package portal

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

const statusPageAdminIndexPath = "/admin/{$}"
const statusPageAdminListPath = "/admin/uptime/statuspage/"
const statusPageAdminEditPath = statusPageAdminListPath + "{page}/change/{$}"
const statusPageAdminPageSize = 50

const statusPageStaffAccessSQL = sharedAccountSessionSQL + `,
status_staff AS (
	SELECT u.id, u.is_superuser
	FROM current_account a JOIN users_user u ON u.id = a.id
	WHERE u.is_staff
),
status_permissions AS (
	SELECT permission.codename
	FROM auth_permission permission
	JOIN django_content_type kind ON kind.id = permission.content_type_id
	WHERE kind.app_label = 'uptime' AND kind.model = 'statuspage'
		AND permission.codename IN ('view_statuspage', 'change_statuspage')
		AND EXISTS (
			SELECT 1 FROM status_staff staff
			WHERE EXISTS (
				SELECT 1 FROM users_user_user_permissions direct
				WHERE direct.user_id = staff.id AND direct.permission_id = permission.id
			) OR EXISTS (
				SELECT 1 FROM users_user_groups membership
				JOIN auth_group_permissions role ON role.group_id = membership.group_id
				WHERE membership.user_id = staff.id AND role.permission_id = permission.id
			)
		)
),
status_admin_access AS (
	SELECT
		EXISTS (SELECT 1 FROM status_staff WHERE is_superuser)
			OR EXISTS (SELECT 1 FROM status_permissions) AS can_view,
		EXISTS (SELECT 1 FROM status_staff WHERE is_superuser)
			OR EXISTS (SELECT 1 FROM status_permissions WHERE codename = 'change_statuspage') AS can_change
)
`

const statusPageAdminListSQL = statusPageStaffAccessSQL + `
SELECT COALESCE((
	SELECT jsonb_agg(jsonb_build_object(
		'id', s.id, 'name', s.name, 'organization', s.organization_name, 'public', s.is_public
	) ORDER BY s.id DESC)
	FROM (
		SELECT s.id, s.name, s.is_public, o.name AS organization_name
		FROM uptime_statuspage s
		JOIN organizations_ext_organization o ON o.id = s.organization_id AND NOT o.is_deleted
		ORDER BY s.id DESC OFFSET $3 LIMIT $4
	) s
), '[]'::jsonb)
FROM status_admin_access access
WHERE access.can_view
`

const statusPageAdminEditSQL = statusPageStaffAccessSQL + `
SELECT s.name, s.slug, o.name, o.slug, s.is_public, access.can_change,
	COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'id', m.id, 'name', m.name, 'selected', link.monitor_id IS NOT NULL
		) ORDER BY lower(m.name), m.id)
		FROM uptime_monitor m
		LEFT JOIN uptime_statuspage_monitors link ON link.monitor_id = m.id AND link.statuspage_id = s.id
		WHERE m.organization_id = o.id
	), '[]'::jsonb)
FROM status_admin_access access
JOIN uptime_statuspage s ON s.id = $3
JOIN organizations_ext_organization o ON o.id = s.organization_id AND NOT o.is_deleted
WHERE access.can_view
`

const statusPageAdminLockSQL = statusPageStaffAccessSQL + `
SELECT EXISTS (
	SELECT 1
	FROM uptime_statuspage s
	JOIN organizations_ext_organization o ON o.id = s.organization_id AND NOT o.is_deleted
	JOIN status_admin_access access ON access.can_change
	WHERE s.id = $3
	FOR UPDATE OF s
)
`

const statusPageAdminSaveSQL = statusPageStaffAccessSQL + `,
managed AS MATERIALIZED (
	SELECT s.id, s.organization_id
	FROM uptime_statuspage s
	JOIN organizations_ext_organization o ON o.id = s.organization_id AND NOT o.is_deleted
	JOIN status_admin_access access ON access.can_change
	WHERE s.id = $3
),
selected AS MATERIALIZED (
	SELECT m.id, page.id AS page_id
	FROM managed page JOIN uptime_monitor m ON m.organization_id = page.organization_id
	WHERE m.id = ANY ($6::int[])
),
writable AS (
	SELECT id FROM managed
	WHERE (SELECT count(*) FROM selected) = cardinality($6::int[])
),
removed AS (
	DELETE FROM uptime_statuspage_monitors link
	USING writable page
	WHERE link.statuspage_id = page.id AND NOT (link.monitor_id = ANY ($6::int[]))
),
added AS (
	INSERT INTO uptime_statuspage_monitors (statuspage_id, monitor_id)
	SELECT selection.page_id, selection.id
	FROM selected selection JOIN writable page ON page.id = selection.page_id
	ON CONFLICT (statuspage_id, monitor_id) DO NOTHING
),
updated AS (
	UPDATE uptime_statuspage s
	SET name = $4, is_public = $5
	FROM writable page
	WHERE s.id = page.id
	RETURNING s.id
)
SELECT EXISTS (SELECT 1 FROM managed), EXISTS (SELECT 1 FROM updated)
`

type statusPageAdminItem struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Organization string `json:"organization"`
	Public       bool   `json:"public"`
}

type statusPageAdminList struct {
	Items    []statusPageAdminItem
	Previous string
	Next     string
}

type statusPageAdminEditor struct {
	ID               int64
	Name             string
	Slug             string
	Organization     string
	OrganizationSlug string
	Public           bool
	CanChange        bool
	Saved            bool
	Error            string
	Monitors         []statusPageAdminMonitor
}

type statusPageAdminMonitor struct {
	ID       int32  `json:"id"`
	Name     string `json:"name"`
	Selected bool   `json:"selected"`
}

func statusPageAdminManageURL(id int64) string {
	return statusPageAdminListPath + strconv.FormatInt(id, 10) + "/change/"
}

func (row statusPageAdminItem) EditURL() string {
	return statusPageAdminManageURL(row.ID)
}

func (page statusPageAdminEditor) EditURL() string {
	return statusPageAdminManageURL(page.ID)
}

func (page statusPageAdminEditor) PublicURL() string {
	return "/status-pages/" + url.PathEscape(page.OrganizationSlug) + "/" + url.PathEscape(page.Slug) + "/"
}

func (p *portal) showStatusPageAdminList(w http.ResponseWriter, r *http.Request) {
	index := int64(0)
	if raw := r.URL.Query().Get("p"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 31)
		if err != nil || value < 0 {
			http.NotFound(w, r)
			return
		}
		index = value
	}

	session, _ := p.accountAPICredentials(r)
	var list statusPageAdminList
	err := p.db.QueryRow(r.Context(), statusPageAdminListSQL, session.accountID, session.passwordVersion[:],
		index*statusPageAdminPageSize, statusPageAdminPageSize+1).Scan(&list.Items)
	if err != nil {
		readError(w, r, "list status pages for staff", err)
		return
	}
	if index > 0 {
		list.Previous = statusPageAdminListPath + "?p=" + strconv.FormatInt(index-1, 10)
	}
	if len(list.Items) > statusPageAdminPageSize {
		list.Items = list.Items[:statusPageAdminPageSize]
		list.Next = statusPageAdminListPath + "?p=" + strconv.FormatInt(index+1, 10)
	}
	render(w, "status-page-admin-list", list)
}

func (p *portal) showStatusPageAdminEditor(w http.ResponseWriter, r *http.Request) {
	p.renderStatusPageAdminEditor(w, r, http.StatusOK, "")
}

func (p *portal) renderStatusPageAdminEditor(w http.ResponseWriter, r *http.Request, status int, message string) {
	session, _ := p.accountAPICredentials(r)
	page := statusPageAdminEditor{
		ID: positiveID(r.PathValue("page")), Saved: r.URL.Query().Get("saved") == "1", Error: message,
	}
	err := p.db.QueryRow(r.Context(), statusPageAdminEditSQL, session.accountID, session.passwordVersion[:], page.ID).
		Scan(&page.Name, &page.Slug, &page.Organization, &page.OrganizationSlug, &page.Public, &page.CanChange, &page.Monitors)
	if err != nil {
		readError(w, r, "read status page for staff", err)
		return
	}
	renderStatus(w, status, "status-page-admin-editor", page)
}

func (p *portal) saveStatusPageAdminEditor(w http.ResponseWriter, r *http.Request) {
	session, _ := p.accountAPICredentials(r)
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10)
	if err := r.ParseForm(); err != nil {
		p.renderStatusPageAdminEditor(w, r, http.StatusBadRequest, "The status page form could not be read.")
		return
	}

	name := strings.TrimSpace(r.PostForm.Get("name"))
	if name == "" || !validGlitchTipAPIText(name, statusPageNameLimit) {
		p.renderStatusPageAdminEditor(w, r, http.StatusUnprocessableEntity, "Enter a page name of 200 characters or fewer.")
		return
	}
	public := r.PostForm.Get("is_public") == "on"
	monitorIDs := make([]int32, 0, len(r.PostForm["monitors"]))
	seen := make(map[int32]bool)
	for _, candidate := range r.PostForm["monitors"] {
		id, err := strconv.ParseInt(candidate, 10, 32)
		if err != nil || id < 1 {
			p.renderStatusPageAdminEditor(w, r, http.StatusUnprocessableEntity, "Select monitors from this organization.")
			return
		}
		if !seen[int32(id)] {
			monitorIDs = append(monitorIDs, int32(id))
			seen[int32(id)] = true
		}
	}

	pageID := positiveID(r.PathValue("page"))
	editable, saved, err := p.saveStatusPageConfiguration(r.Context(), session, pageID, name, public, monitorIDs)
	switch {
	case err != nil:
		readError(w, r, "update status page for staff", err)
	case !editable:
		http.NotFound(w, r)
	case !saved:
		p.renderStatusPageAdminEditor(w, r, http.StatusUnprocessableEntity, "Select monitors from this organization.")
	default:
		http.Redirect(w, r, statusPageAdminManageURL(pageID)+"?saved=1", http.StatusSeeOther)
	}
}

func (p *portal) saveStatusPageConfiguration(ctx context.Context, session browserSession, pageID int64,
	name string, public bool, monitorIDs []int32,
) (editable, saved bool, err error) {
	tx, err := p.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return false, false, err
	}
	defer tx.Rollback(ctx)

	// Acquire the page lock in a separate statement. The update then takes a
	// fresh snapshot that includes any monitor selection saved while we waited.
	err = tx.QueryRow(ctx, statusPageAdminLockSQL, session.accountID, session.passwordVersion[:], pageID).Scan(&editable)
	if err != nil || !editable {
		return false, false, err
	}
	err = tx.QueryRow(ctx, statusPageAdminSaveSQL, session.accountID, session.passwordVersion[:],
		pageID, name, public, monitorIDs).Scan(&editable, &saved)
	if err != nil {
		return false, false, err
	}
	return editable, saved, tx.Commit(ctx)
}
