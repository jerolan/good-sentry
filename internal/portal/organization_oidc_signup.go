package portal

import (
	"context"
	"errors"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/jackc/pgx/v5"
)

// A provider attached to the organization acts as an invitation even when
// public signup is off. Never attach an existing address to a new subject.
func (p *portal) registerOIDCAccount(ctx context.Context, app oidcApp, id *oidc.IDToken) error {
	var claims struct {
		Email    string `json:"email"`
		Verified bool   `json:"email_verified"`
	}
	if id.Claims(&claims) != nil || !claims.Verified || !validAPIText(id.Subject, 191) {
		return errors.New("missing verified identity")
	}
	email, issues := validateAccountEmailInput(claims.Email, false)
	if len(issues) != 0 {
		return errors.New("invalid provider address")
	}
	return pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		// Lock the current binding before deciding who may join and which role
		// the first user receives. A removed or edited binding cancels the signup.
		var org int64
		var err error
		if app.Org == "" {
			// Lock the instance provider before checking that it is still unbound.
			var providerID int64
			err = tx.QueryRow(ctx, `SELECT id FROM socialaccount_socialapp
   WHERE id=$1 AND provider_id=$2 AND provider='openid_connect' AND client_id=$3
   AND settings->>'server_url' IN ($4,$4::text || '/.well-known/openid-configuration')
   FOR UPDATE`, app.ID, app.Provider, app.Client, app.Issuer).Scan(&providerID)
			if err != nil {
				return err
			}
			var bound bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM organizations_ext_organizationsocialapp WHERE social_app_id=$1)`, providerID).Scan(&bound)
			if err == nil && bound {
				return errors.New("instance provider scope changed")
			}
		} else {
			err = tx.QueryRow(ctx, `SELECT o.id FROM organizations_ext_organization o
  JOIN organizations_ext_organizationsocialapp l ON l.organization_id=o.id
  JOIN socialaccount_socialapp a ON a.id=l.social_app_id
  WHERE o.slug=$1 AND o.is_active AND NOT o.is_deleted AND a.id=$2 AND a.provider_id=$3
  AND a.provider='openid_connect' AND a.client_id=$4
  AND a.settings->>'server_url' IN ($5,$5::text || '/.well-known/openid-configuration')
  FOR UPDATE OF o,l,a`, app.Org, app.ID, app.Provider, app.Client, app.Issuer).Scan(&org)
		}
		if err != nil {
			return err
		}
		if err := lockSignupEmail(ctx, tx, email); err != nil {
			return err
		}
		var user int64
		err = tx.QueryRow(ctx, `INSERT INTO users_user (email,password,name,created,last_login,subscribe_by_default,options,is_superuser,is_staff,is_active)
    SELECT $1::varchar,$2,'',now(),now(),true,'{}'::jsonb,false,false,true
    WHERE NOT EXISTS (SELECT FROM account_emailaddress WHERE email COLLATE case_insensitive=$1)
    AND NOT EXISTS (SELECT FROM organizations_ext_organizationuser WHERE email COLLATE case_insensitive=$1)
    RETURNING id`, email, "!"+oidcRandom()).Scan(&user)
		if err != nil {
			return err
		}
		// A tenant may grant its own membership. Only an issuer trusted
		// by the operator can attest an address across the entire instance.
		verified := p.trustedEmailIssuer != "" && app.Issuer == p.trustedEmailIssuer
		_, err = tx.Exec(ctx, `INSERT INTO account_emailaddress (user_id,email,"primary",verified) VALUES ($1,$2,true,$3)`, user, email, verified)
		if err != nil {
			return err
		}
		// Store only the claims needed for identity continuity, never bearer tokens.
		profile := map[string]any{"sub": id.Subject, "email": claims.Email, "email_verified": true}
		data := map[string]any{"userinfo": profile, "id_token": map[string]any{"iss": app.Issuer, "sub": id.Subject, "aud": app.Client, "email": claims.Email, "email_verified": true}}
		_, err = tx.Exec(ctx, `INSERT INTO socialaccount_socialaccount (user_id,provider,uid,last_login,date_joined,extra_data)
    VALUES ($1,$2,$3,now(),now(),$4)`, user, app.Provider, id.Subject, data)
		if err != nil || app.Org == "" {
			return err
		}
		_, err = tx.Exec(ctx, `WITH added AS (
    INSERT INTO organizations_ext_organizationuser (organization_id,user_id,role,created,modified)
    SELECT $1,$2,CASE WHEN EXISTS (SELECT FROM organizations_ext_organizationuser WHERE organization_id=$1 AND user_id IS NOT NULL) THEN 0 ELSE 3 END,now(),now()
    RETURNING organization_id,id,role)
    INSERT INTO organizations_ext_organizationowner (organization_id,organization_user_id)
    SELECT organization_id,id FROM added WHERE role=3`, org, user)
		return err
	})
}
