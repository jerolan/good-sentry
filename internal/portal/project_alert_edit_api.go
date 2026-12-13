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

const supportedProjectAlertRecipientsSQL = `
SELECT CASE WHEN $2::boolean
	THEN count(*) = 1 AND count(*) FILTER (
		WHERE recipient_type = 'webhook' AND ($3::bigint = 0 OR id = $3)
	) = 1
	ELSE count(*) FILTER (WHERE recipient_type <> 'email' OR url <> '') = 0
END
FROM alerts_alertrecipient WHERE alert_id = $1
`

const projectAlertEditSQL = `
WITH edited AS (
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
	SELECT id, $9::text, $10, '{}'::jsonb, $11::varchar[]
	FROM edited WHERE $9 <> ''
	ON CONFLICT (alert_id, recipient_type, url) DO UPDATE
	SET tags_to_add = CASE WHEN $12::boolean THEN EXCLUDED.tags_to_add ELSE alerts_alertrecipient.tags_to_add END
	RETURNING *
),
removed_recipient AS (
	DELETE FROM alerts_alertrecipient r USING edited
	WHERE r.alert_id = edited.id AND (
		($9 = '' AND r.recipient_type = 'email' AND r.url = '')
		OR ($9 = 'webhook' AND r.recipient_type = 'webhook' AND r.url <> $10)
	)
)
SELECT jsonb_build_object(` + projectAlertRuleFieldsSQL + `,
	'alertRecipients', COALESCE((
		SELECT jsonb_agg(jsonb_build_object(` + projectAlertRecipientFieldsSQL + `))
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
	if valid && input.recipient.destination != nil {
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
		if validatePublicTargetHost(ctx, input.recipient.destination.Hostname()) != nil {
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
		writeAPIError(w, http.StatusUnprocessableEntity, "Expected a valid standard email rule or an existing rule with one updated generic webhook.")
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
	recipient := changes.input.recipient
	var destination string
	if recipient.destination != nil {
		destination = recipient.destination.String()
	}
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
		if err := tx.QueryRow(ctx, supportedProjectAlertRecipientsSQL, *target, recipient.kind == "webhook", changes.webhookID).Scan(&supported); err != nil {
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
			recipient.kind, destination, recipient.tags, recipient.tagsProvided,
		).Scan(&result.document)
	})
	return result, unsupported, err
}
