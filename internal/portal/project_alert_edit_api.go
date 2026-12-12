package portal

import (
	"context"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
)

const projectAlertDetailPath = "/api/0/projects/{organization}/{project}/alerts/{alert}/{$}"

const projectAlertWriteTargetSQL = organizationScopedViewerSQL + `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT viewer_role FROM organization_scope), -1),
	EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
	(SELECT a.id FROM alerts_projectalert a
	JOIN projects_project p ON p.id = a.project_id
	JOIN organization_scope o ON o.id = p.organization_id
	WHERE $7::boolean AND o.viewer_allowed AND NOT p.is_deleted AND p.slug = $9 AND a.id = $10
		AND ($11::bigint = 0 OR p.id = $11)
	FOR UPDATE OF a)
`

const projectAlertHasOtherRecipientsSQL = `
SELECT EXISTS (
	SELECT 1 FROM alerts_alertrecipient
	WHERE alert_id = $1 AND (recipient_type <> 'email' OR url <> '')
)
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
	SELECT id, 'email', '', '{}'::jsonb, $10::varchar[]
	FROM edited WHERE $9::boolean
	ON CONFLICT (alert_id, recipient_type, url) DO UPDATE
	SET tags_to_add = CASE WHEN $11::boolean THEN EXCLUDED.tags_to_add ELSE alerts_alertrecipient.tags_to_add END
	RETURNING *
),
removed_recipient AS (
	DELETE FROM alerts_alertrecipient r USING edited
	WHERE r.alert_id = edited.id AND r.recipient_type = 'email' AND r.url = '' AND NOT $9::boolean
)
SELECT jsonb_build_object(` + projectAlertRuleFieldsSQL + `,
	'alertRecipients', COALESCE((
		SELECT jsonb_agg(jsonb_build_object(` + projectAlertRecipientFieldsSQL + `))
		FROM saved_recipient recipient
	), '[]'::jsonb)
) FROM edited a
`

func (p *portal) editProjectAlertAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	if !p.loginTransportAllowed(r) {
		writeGlitchTipAPIError(w, http.StatusForbidden, "Alert rule editing requires HTTPS")
		return
	}
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusForbidden, "CSRF check Failed")
		return
	}
	alertID, idError := strconv.ParseInt(r.PathValue("alert"), 10, 64)
	if idError != nil || alertID <= 0 {
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
		return
	}
	fields := readGlitchTipAPIFields(w, r, 64<<10)
	input, valid := readProjectAlertInput(fields)
	changes := projectAlertChanges{
		input: input, name: fields["name"] != nil,
		timespan: projectAlertField(fields, "timespanMinutes", "timespan_minutes") != nil,
		quantity: fields["quantity"] != nil, uptime: fields["uptime"] != nil,
		environments: fields["environments"] != nil,
	}
	result, hasOtherRecipients, err := p.queryProjectAlertEdit(r.Context(), session, token,
		r.PathValue("organization"), r.PathValue("project"), 0, alertID, changes, valid)
	switch {
	case err != nil:
		readError(w, r, "edit project alert", err)
	case !result.authenticated:
		writeGlitchTipAPIError(w, http.StatusForbidden, "CSRF check Failed")
	case !valid || hasOtherRecipients:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected a valid rule with a standard email recipient or no recipients.")
	case !result.scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied. This endpoint requires one of "+
			projectAlertWriteScopeNames+"; your token grants none of them.")
	case result.viewerRole < 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
	case !result.roleAllowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(result.viewerRole,
			projectAlertWriteScopesByRole[:], glitchTipProjectWriteScopes, projectAlertWriteScopeNames))
	case len(result.document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_, _ = w.Write(result.document)
	}
}

type projectAlertChanges struct {
	input                                          projectAlertInput
	name, timespan, quantity, uptime, environments bool
}

func (p *portal) queryProjectAlertEdit(ctx context.Context, session browserSession, token, organization,
	projectSlug string, projectID, alertID int64, changes projectAlertChanges, valid bool,
) (scopedOrganizationResult, bool, error) {
	orgID, slug := glitchTipAPIOrganization(organization)
	var result scopedOrganizationResult
	var hasOtherRecipients bool
	err := pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		var target *int64
		err := tx.QueryRow(ctx, projectAlertWriteTargetSQL, session.accountID, session.passwordVersion[:],
			token, glitchTipProjectWriteScopes, orgID, slug, valid, projectAlertWriteScopesByRole[:],
			projectSlug, alertID, projectID,
		).Scan(&result.authenticated, &result.scoped, &result.viewerRole, &result.roleAllowed, &target)
		if err != nil || target == nil {
			return err
		}
		err = tx.QueryRow(ctx, projectAlertHasOtherRecipientsSQL, *target).Scan(&hasOtherRecipients)
		if err != nil || hasOtherRecipients {
			return err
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
			changes.input.email.enabled, changes.input.email.tags, changes.input.email.tagsProvided,
		).Scan(&result.document)
	})
	return result, hasOtherRecipients, err
}
