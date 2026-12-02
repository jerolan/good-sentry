package portal

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

const (
	glitchTipOrganizationCreateScopes = 3 << 11
	organizationNameLimit             = 200
	organizationBootstrapLock         = 7835462402
)

var (
	errOrganizationCreateScope  = errors.New("organization write scope required")
	errOrganizationCreateName   = errors.New("invalid organization name")
	errOrganizationCreateClosed = errors.New("organization creation is not open")
)

var organizationOwnerAccess = append(append([]string{}, glitchTipAccountTokenScopes...), "org:integrations")

const organizationCreateActorSQL = organizationAPICredentialSQL + `
SELECT c.user_id, c.allowed, u.is_superuser
FROM credential c JOIN users_user u ON u.id = c.user_id
WHERE u.is_active
FOR SHARE OF u`

const insertOrganizationWithOwnerSQL = `
WITH created AS (
	INSERT INTO organizations_ext_organization (
		name, slug, is_active, created, modified, is_accepting_events, open_membership, scrub_ip_addresses,
		event_throttle_rate, stripe_customer_id, is_deleted, metered_billing_enabled,
		overage_spend_cap_cents, overage_last_reported_units, overage_cycle_quota
	)
	VALUES ($1, $2, true, statement_timestamp(), statement_timestamp(), true, true, true,
		0, '', false, false, 0, 0, 0)
	ON CONFLICT (slug) DO NOTHING
	RETURNING *
),
member AS (
	INSERT INTO organizations_ext_organizationuser (organization_id, user_id, role, created, modified)
	SELECT id, $3, 3, statement_timestamp(), statement_timestamp() FROM created
	RETURNING id, organization_id
),
owner AS (
	INSERT INTO organizations_ext_organizationowner (organization_id, organization_user_id)
	SELECT organization_id, id FROM member
	RETURNING organization_id
)
SELECT ` + organizationCatalogDocumentSQL + ` || jsonb_build_object(
	'openMembership', o.open_membership, 'projects', '[]'::jsonb, 'teams', '[]'::jsonb,
	'access', to_jsonb($4::text[])
)
FROM created o JOIN owner ON owner.organization_id = o.id`

func (p *portal) createOrganizationAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var name *string
	fields := readGlitchTipAPIFields(w, r, 16<<10)
	valid := json.Unmarshal(fields["name"], &name) == nil && name != nil &&
		validGlitchTipAPIText(*name, organizationNameLimit)
	var document json.RawMessage
	err := pgx.BeginFunc(r.Context(), p.db, func(tx pgx.Tx) error {
		var actor int64
		var scoped, superuser bool
		if err := tx.QueryRow(r.Context(), organizationCreateActorSQL,
			session.accountID, session.passwordVersion[:], token, glitchTipOrganizationCreateScopes).
			Scan(&actor, &scoped, &superuser); err != nil {
			return err
		}
		if !valid {
			return errOrganizationCreateName
		}
		if !scoped {
			return errOrganizationCreateScope
		}
		if !p.allowOrgCreate {
			if err := checkOrganizationBootstrap(r.Context(), tx, superuser); err != nil {
				return err
			}
		}
		created, err := insertOrganizationWithOwner(r.Context(), tx, actor, *name)
		document = created
		return err
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case errors.Is(err, errOrganizationCreateName):
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Expected an organization name of at most 200 characters.")
	case errors.Is(err, errOrganizationCreateScope):
		writeGlitchTipAPIError(w, http.StatusForbidden, "Permission denied")
	case errors.Is(err, errOrganizationCreateClosed):
		writeGlitchTipAPIError(w, http.StatusForbidden, "Organization creation is not open")
	case err != nil:
		slog.ErrorContext(r.Context(), "organization creation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(document)
	}
}

func checkOrganizationBootstrap(ctx context.Context, tx pgx.Tx, superuser bool) error {
	// Serialize all writers in closed mode so only one ordinary actor can claim the first organization.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1::bigint)", organizationBootstrapLock); err != nil {
		return err
	}
	if superuser {
		return nil
	}
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM organizations_ext_organization)").Scan(&exists); err != nil {
		return err
	}
	if exists {
		return errOrganizationCreateClosed
	}
	return nil
}

func insertOrganizationWithOwner(ctx context.Context, tx pgx.Tx, actor int64, name string) (json.RawMessage, error) {
	base := organizationSlugFromName(name)
	slug := base
	for suffixLength := 2; suffixLength < organizationNameLimit; suffixLength++ {
		var document json.RawMessage
		err := tx.QueryRow(ctx, insertOrganizationWithOwnerSQL, name, slug, actor, organizationOwnerAccess).
			Scan(&document)
		if !errors.Is(err, pgx.ErrNoRows) {
			return document, err
		}
		suffix := "-" + hex.EncodeToString(randomBytes((suffixLength + 1) / 2))[:suffixLength]
		slug = strings.TrimRight(base[:min(len(base), organizationNameLimit-len(suffix))], "-") + suffix
	}
	return nil, errors.New("could not assign an organization slug")
}

func organizationSlugFromName(name string) string {
	slug := slugFromName(name, organizationNameLimit)
	switch slug {
	case "login", "register", "app", "profile", "organizations", "settings", "issues",
		"performance", "_health", "rest-auth", "api", "accept", "stripe", "admin", "status_page",
		"__debug__", "finalize":
		return slug + "-1"
	}
	if slug != "" && strings.Trim(slug, "0123456789") == "" {
		return slug[:min(len(slug), organizationNameLimit-2)] + "-1"
	}
	return slug
}
