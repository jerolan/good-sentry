package portal

import (
	"net/http"
	"time"
)

const publicStatusPagePath = "/status-pages/{organization}/{page}/{$}"

const publicStatusPageSQL = sharedAccountSessionSQL + `,
visible_page AS (
	SELECT s.id, s.name, s.organization_id
	FROM uptime_statuspage s
	JOIN organizations_ext_organization o ON o.id = s.organization_id
	WHERE o.slug = $3 AND s.slug = $4 AND NOT o.is_deleted
		AND (s.is_public OR EXISTS (
			SELECT 1 FROM current_account a
			JOIN organizations_ext_organizationuser member ON member.user_id = a.id
			WHERE member.organization_id = o.id
		))
)
SELECT p.name, COALESCE((
	SELECT jsonb_agg(jsonb_build_object(
		'name', m.name, 'is_up', m.cached_is_up, 'last_change', m.cached_last_change
	) ORDER BY m.id)
	FROM uptime_statuspage_monitors link
	JOIN uptime_monitor m ON m.id = link.monitor_id AND m.organization_id = p.organization_id
	WHERE link.statuspage_id = p.id
), '[]'::jsonb)
FROM visible_page p
`

type statusPageView struct {
	Name     string
	Monitors []statusPageMonitor
}

type statusPageMonitor struct {
	Name       string     `json:"name"`
	IsUp       *bool      `json:"is_up"`
	LastChange *time.Time `json:"last_change"`
}

func (monitor statusPageMonitor) Status() string {
	switch {
	case monitor.IsUp == nil:
		return "unknown"
	case *monitor.IsUp:
		return "up"
	default:
		return "down"
	}
}

func (monitor statusPageMonitor) Timestamp() string {
	return monitor.LastChange.UTC().Format(time.RFC3339Nano)
}

func (monitor statusPageMonitor) ChangedAt() string {
	return monitor.LastChange.UTC().Format("Jan 2, 2006 at 15:04 UTC")
}

func (p *portal) showPublicStatusPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	session, _ := p.accountAPICredentials(r)

	var page statusPageView
	err := p.db.QueryRow(r.Context(), publicStatusPageSQL, session.accountID, session.passwordVersion[:],
		r.PathValue("organization"), r.PathValue("page")).Scan(&page.Name, &page.Monitors)
	if err != nil {
		readError(w, r, "read status page", err)
		return
	}
	render(w, "status-page", page)
}
