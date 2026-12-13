package portal

import (
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

const projectAlertSettingsSQL = `
SELECT rule.id, rule.name, COALESCE(rule.quantity, 0), COALESCE(rule.timespan_minutes, 0),
	rule.uptime, rule.environments, ARRAY (
		SELECT recipient.recipient_type FROM alerts_alertrecipient recipient
		WHERE recipient.alert_id = rule.id ORDER BY recipient.id
	), NOT EXISTS (
		SELECT 1 FROM alerts_alertrecipient recipient
		WHERE recipient.alert_id = rule.id AND (recipient.recipient_type <> 'email' OR recipient.url <> '')
	)
FROM alerts_projectalert rule
JOIN projects_project p ON p.id = rule.project_id
JOIN organizations_ext_organization o ON o.id = p.organization_id
WHERE rule.project_id = $1 AND NOT p.is_deleted AND NOT o.is_deleted
	AND ($2::bigint = 0 OR EXISTS (
		SELECT 1 FROM organizations_ext_organizationuser m
		WHERE m.organization_id = o.id AND m.user_id = $2
	))
ORDER BY rule.created DESC, rule.id DESC
LIMIT $3
`

type projectAlertSetting struct {
	ID                int64
	Editable          bool
	Name              string
	Quantity, Minutes int16
	Uptime            bool
	Environments      []string
	Recipients        []string
}

func (rule projectAlertSetting) CanTestWebhook() bool {
	return slices.Contains(rule.Recipients, "webhook")
}

func (rule projectAlertSetting) CanEditGroup() bool {
	if len(rule.Recipients) < 2 {
		return false
	}
	for _, kind := range rule.Recipients {
		if kind != "email" && kind != "webhook" {
			return false
		}
	}
	return true
}

func (rule projectAlertSetting) CanEditWebhook() bool {
	return len(rule.Recipients) == 1 && rule.Recipients[0] == "webhook"
}

func (rule projectAlertSetting) EventThreshold() bool {
	return rule.Quantity > 0 && rule.Minutes > 0
}

func (rule projectAlertSetting) Label() string {
	switch {
	case rule.Name != "":
		return rule.Name
	case rule.Uptime && rule.EventThreshold():
		return "Event and uptime alert"
	case rule.Uptime:
		return "Uptime alert"
	default:
		return "Event alert"
	}
}

func (p *portal) showProjectAlerts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	projectID := positiveID(r.PathValue("project"))
	selected, err := p.project(ctx, projectID)
	if err != nil {
		readError(w, r, "read project for alerts", err)
		return
	}
	rows, err := p.db.Query(ctx, projectAlertSettingsSQL, projectID, currentAccountID(ctx), catalogMaxPageSize)
	if err != nil {
		readError(w, r, "list project alerts", err)
		return
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (projectAlertSetting, error) {
		var rule projectAlertSetting
		err := row.Scan(&rule.ID, &rule.Name, &rule.Quantity, &rule.Minutes, &rule.Uptime, &rule.Environments, &rule.Recipients, &rule.Editable)
		return rule, err
	})
	if err != nil {
		readError(w, r, "list project alerts", err)
		return
	}
	canWrite, err := p.browserProjectAlertPermission(ctx, selected.OrganizationID, projectWriteScopes, projectAlertWriteScopesByRole[:])
	if err != nil {
		readError(w, r, "check alert creation access", err)
		return
	}
	render(w, "projectAlerts", struct {
		Project  project
		Rules    []projectAlertSetting
		CanWrite bool
	}{selected, rules, canWrite})
}
