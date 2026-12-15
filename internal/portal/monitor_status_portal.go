package portal

import "net/http"

const monitorStatusSQL = sharedAccountSessionSQL + `
SELECT m.name, m.cached_is_up, m.cached_last_change, m.monitor_type, m.interval, m.confirmation_threshold,
 COALESCE(p.name, ''), COALESCE(e.name, '')
FROM current_account a
JOIN organizations_ext_organizationuser member ON member.user_id=a.id
JOIN organizations_ext_organization o ON o.id=member.organization_id AND NOT o.is_deleted
JOIN uptime_monitor m ON m.organization_id=o.id
LEFT JOIN projects_project p ON p.id=m.project_id AND p.organization_id=o.id AND NOT p.is_deleted
LEFT JOIN environments_environment e ON e.id=m.environment_id AND e.organization_id=o.id
WHERE o.slug=$3 AND m.id=$4`

func (p *portal) showMonitorStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	session, _ := currentBrowserSession(r.Context())
	if session.accountID <= 0 {
		http.Error(w, "Account sign-in required", http.StatusUnauthorized)
		return
	}
	var page struct {
		statusPageMonitor
		Kind, Project, Environment string
		Interval, Threshold        int
	}
	err := p.db.QueryRow(r.Context(), monitorStatusSQL, session.accountID, session.passwordVersion[:],
		r.PathValue("organization"), positiveID(r.PathValue("monitor"))).Scan(&page.Name, &page.IsUp, &page.LastChange, &page.Kind, &page.Interval, &page.Threshold, &page.Project, &page.Environment)
	if err != nil {
		readError(w, r, "read monitor status", err)
		return
	}
	render(w, "monitor-status", page)
}
