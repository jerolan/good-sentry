package portal

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const projectAlertDetailPath = "/api/0/projects/{organization}/{project}/alerts/{alert}/{$}"

const projectAlertTargetSQL = organizationScopedViewerSQL + `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(SELECT a.id FROM alerts_projectalert a
	JOIN projects_project p ON p.id = a.project_id
	JOIN organization_scope o ON o.id = p.organization_id
	WHERE $7::boolean AND o.viewer_allowed AND NOT p.is_deleted AND p.slug = $9 AND a.id = $10
		AND ($11::bigint = 0 OR p.id = $11)`

const projectAlertWriteTargetSQL = projectAlertTargetSQL + ` FOR UPDATE OF a)`
const projectAlertReadTargetSQL = projectAlertTargetSQL + `)`

// REST replaces the whole list. The single-recipient form must still match
// the type and identity it displayed before the rule was locked.
const supportedProjectAlertRecipientsSQL = `
SELECT CASE
	WHEN NOT $4::boolean THEN count(*) FILTER (
		WHERE recipient_type <> 'webhook' AND (recipient_type <> 'email' OR url <> '')
	) = 0
	WHEN $2::boolean
	THEN count(*) = 1 AND count(*) FILTER (
		WHERE recipient_type = 'webhook' AND ($3::bigint = 0 OR id = $3)
	) = 1
	ELSE count(*) FILTER (WHERE recipient_type <> 'email' OR url <> '') = 0
END
FROM alerts_alertrecipient WHERE alert_id = $1
`

const projectAlertEditSQL = `
WITH incoming AS (
	SELECT * FROM ROWS FROM (jsonb_to_recordset($9::jsonb) AS (
		kind text, url text, tags varchar[], tags_provided boolean
	)) WITH ORDINALITY
), edited AS (
	UPDATE alerts_projectalert SET
		name = COALESCE($2, name),
		timespan_minutes = CASE WHEN $3::boolean THEN $4::smallint ELSE timespan_minutes END,
		quantity = CASE WHEN $5::boolean THEN $6::smallint ELSE quantity END,
		uptime = COALESCE($7, uptime),
		environments = COALESCE($8::varchar[], environments)
	WHERE id = $1
	RETURNING *
),
saved_recipient AS (
	INSERT INTO alerts_alertrecipient (alert_id, recipient_type, url, config, tags_to_add)
	SELECT a.id, r.kind, r.url, '{}'::jsonb, r.tags
	FROM edited a CROSS JOIN incoming r ORDER BY r.ordinality
	ON CONFLICT (alert_id, recipient_type, url) DO UPDATE
	SET tags_to_add = CASE WHEN EXISTS (
		SELECT 1 FROM incoming i WHERE i.kind = EXCLUDED.recipient_type AND i.url = EXCLUDED.url AND i.tags_provided
	) THEN EXCLUDED.tags_to_add ELSE alerts_alertrecipient.tags_to_add END
	RETURNING *
),
removed_recipient AS (
	DELETE FROM alerts_alertrecipient r USING edited
	WHERE r.alert_id = edited.id AND NOT EXISTS (
		SELECT 1 FROM incoming i WHERE i.kind = r.recipient_type AND i.url = r.url
	)
)
SELECT jsonb_build_object(` + projectAlertRuleFieldsSQL + `,
	'alertRecipients', COALESCE((
		SELECT jsonb_agg(jsonb_build_object(` + projectAlertRecipientFieldsSQL + `) ORDER BY recipient.id)
		FROM saved_recipient recipient
	), '[]'::jsonb)
) FROM edited a
`

func (p *portal) editProjectAlertAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeAPIError(w, http.StatusForbidden, "Alert rule editing requires HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}
	alertID, idError := strconv.ParseInt(r.PathValue("alert"), 10, 64)
	if idError != nil || alertID <= 0 {
		writeAPIError(w, http.StatusNotFound, "Not found.")
		return
	}
	fields := readAPIFields(w, r, 64<<10)
	input, valid := readProjectAlertInput(fields)
	changes := projectAlertChanges{
		input: input, name: fields["name"] != nil,
		timespan: projectAlertField(fields, "timespanMinutes", "timespan_minutes") != nil,
		quantity: fields["quantity"] != nil, uptime: fields["uptime"] != nil,
		environments: fields["environments"] != nil,
	}
	ctx := r.Context()
	organization, projectSlug := r.PathValue("organization"), r.PathValue("project")
	if valid && input.hasWebhook() {
		// Authorize this exact existing rule before resolving the hostname.
		// The transaction rechecks access and locks the rule before editing it.
		args := projectAlertEditArgs(session, token, organization, projectSlug, 0, alertID, true)
		var access scopedOrganizationResult
		var target *int64
		err := p.db.QueryRow(ctx, projectAlertReadTargetSQL, args...).
			Scan(&access.authenticated, &access.scoped, &access.viewerRole, &access.roleAllowed, &target)
		if err != nil {
			readError(w, r, "check project alert edit access", err)
			return
		}
		if writeProjectAlertEditRejection(w, access, true, false, target != nil) {
			return
		}
		if !input.publicDestinations(ctx) {
			writeAPIError(w, http.StatusUnprocessableEntity, "Expected a public webhook destination.")
			return
		}
	}
	result, unsupported, err := p.queryProjectAlertEdit(ctx, session, token,
		organization, projectSlug, 0, alertID, changes, valid)
	if err != nil {
		readError(w, r, "edit project alert", err)
		return
	}
	if !writeProjectAlertEditRejection(w, result, valid, unsupported, len(result.document) != 0) {
		_, _ = w.Write(result.document)
	}
}

func writeProjectAlertEditRejection(w http.ResponseWriter, result scopedOrganizationResult, valid, unsupported, found bool) bool {
	switch {
	case !result.authenticated:
		writeAPIError(w, http.StatusForbidden, "CSRF check Failed")
	case !valid || unsupported:
		writeAPIError(w, http.StatusUnprocessableEntity, "Expected a valid rule with standard email or generic webhook recipients.")
	case !result.scoped:
		writeAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			projectAlertWriteScopeNames+"; your token grants none of them.")
	case result.viewerRole < 0:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !result.roleAllowed:
		writeAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(result.viewerRole,
			projectAlertWriteScopesByRole[:], projectWriteScopes, projectAlertWriteScopeNames))
	case !found:
		writeAPIError(w, http.StatusNotFound, "Not found.")
	default:
		return false
	}
	return true
}

func projectAlertEditArgs(session browserSession, token, organization, projectSlug string,
	projectID, alertID int64, valid bool,
) []any {
	orgID, slug := parseOrganizationSelector(organization)
	return []any{session.accountID, session.passwordVersion[:], token, projectWriteScopes,
		orgID, slug, valid, projectAlertWriteScopesByRole[:], projectSlug, alertID, projectID}
}

type projectAlertChanges struct {
	webhookID                                      int64 // Browser edits must still target the recipient shown on the form.
	input                                          projectAlertInput
	name, timespan, quantity, uptime, environments bool
}

func (p *portal) queryProjectAlertEdit(ctx context.Context, session browserSession, token, organization,
	projectSlug string, projectID, alertID int64, changes projectAlertChanges, valid bool,
) (scopedOrganizationResult, bool, error) {
	args := projectAlertEditArgs(session, token, organization, projectSlug, projectID, alertID, valid)
	var result scopedOrganizationResult
	var unsupported bool
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var target *int64
		err := tx.QueryRow(ctx, projectAlertWriteTargetSQL, args...).
			Scan(&result.authenticated, &result.scoped, &result.viewerRole, &result.roleAllowed, &target)
		if err != nil || target == nil {
			return err
		}
		var supported bool
		if err := tx.QueryRow(ctx, supportedProjectAlertRecipientsSQL, *target, changes.input.hasWebhook(), changes.webhookID, projectID != 0).Scan(&supported); err != nil {
			return err
		}
		if !supported {
			unsupported = true
			return nil
		}

		var name *string
		if changes.name {
			name = &changes.input.name
		}
		var uptime *bool
		if changes.uptime {
			uptime = &changes.input.uptime
		}
		var environments []string
		if changes.environments {
			environments = changes.input.environments
		}
		return tx.QueryRow(ctx, projectAlertEditSQL, *target, name,
			changes.timespan, changes.input.timespan,
			changes.quantity, changes.input.quantity, uptime, environments,
			changes.input.recipientRows(),
		).Scan(&result.document)
	})
	return result, unsupported, err
}
