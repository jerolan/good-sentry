package portal

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

type providerInput struct {
	name, brand, client, secret, issuer string
}

func (p *portal) saveProviderPage(w http.ResponseWriter, r *http.Request) {
	session, ok := p.organizationBrowserSession(w, r)
	if !ok {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if r.ParseForm() != nil {
		http.Error(w, "Invalid provider form", 400)
		return
	}
	f := r.PostForm
	input := providerInput{f.Get("name"), f.Get("provider"), f.Get("clientID"), f.Get("clientSecret"), f.Get("serverUrl")}
	if !f.Has("provider") {
		input.brand = "openid_connect"
	}
	p.saveProvider(w, r, session, "", input, true)
}

func (p *portal) saveProviderAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if session.accountID <= 0 && token == "" {
		writeAPIError(w, 403, "CSRF check Failed")
		return
	}
	fields := readAPIFields(w, r, 16<<10)
	field := func(key, alias string) string {
		raw, ok := fields[key]
		if !ok {
			raw = fields[alias]
		}
		var value string
		_ = json.Unmarshal(raw, &value)
		return value
	}
	input := providerInput{field("name", "name"), field("provider", "provider"), field("clientID", "client_id"), field("clientSecret", "client_secret"), field("serverUrl", "server_url")}
	if _, ok := fields["provider"]; !ok {
		input.brand = "openid_connect"
	}
	if r.Method == http.MethodPut && input.secret == "" {
		raw, ok := fields["clientSecret"]
		if !ok {
			raw = fields["client_secret"]
		}
		if raw != nil && string(raw) != "null" {
			writeAPIError(w, 422, "Omit the secret to keep the current value.")
			return
		}
	}
	p.saveProvider(w, r, session, token, input, false)
}

func (input providerInput) settings(edit bool) (map[string]string, int, string) {
	if input.name == "" || input.client == "" || (!edit && input.secret == "") || !validAPIText(input.name, 40) ||
		!validAPIText(input.client, 191) || !validAPIText(input.secret, 191) || !validAPIText(input.issuer, 500) ||
		(input.brand != "openid_connect" && input.brand != "google") {
		return nil, 422, "Check the provider name, type, client ID and secret."
	}
	if input.brand == "google" {
		return map[string]string{"brand": "google", "server_url": "https://accounts.google.com"}, 0, ""
	}
	issuer := strings.TrimRight(strings.TrimSpace(input.issuer), "/")
	if issuer == "" {
		return nil, 400, "Server URL is required"
	}
	u, err := url.Parse(issuer)
	if err != nil || !validHTTPProbeURL(u) || u.Scheme != "https" {
		return nil, 400, "Server URL must be an https:// URL without credentials"
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip, err := netip.ParseAddr(host); err == nil {
		if !publicUptimeIP(ip) {
			return nil, 400, "Server URL must be a public address"
		}
	} else if !strings.Contains(host, ".") || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal") {
		return nil, 400, "Server URL must be a public hostname"
	}
	return map[string]string{"server_url": issuer}, 0, ""
}

// Serialize additions before counting. The next statement gets a fresh
// snapshot after any competing registration commits.
const lockProviderOrganizationSQL = organizationScopedViewerSQL + `,
locked AS (
 SELECT o.id,o.slug FROM organizations_ext_organization o
 JOIN organization_scope s ON s.id=o.id
 JOIN organizations_ext_organizationuser m ON m.id=s.viewer_member_id AND m.organization_id=o.id
 WHERE s.viewer_allowed AND NOT o.is_deleted AND m.role=s.viewer_role AND m.role >= $7
 FOR UPDATE OF o,m
)
SELECT EXISTS(SELECT 1 FROM credential), EXISTS(SELECT 1 FROM credential WHERE allowed),
 COALESCE((SELECT viewer_role FROM organization_scope),-1),
 (SELECT id FROM locked), (SELECT slug FROM locked)`

const insertProviderSQL = `WITH added AS (
 INSERT INTO socialaccount_socialapp (name,provider,provider_id,client_id,secret,key,settings)
 VALUES ($1,'openid_connect',$2,$3,$4,'',$5::jsonb)
 RETURNING id,name,provider,provider_id,client_id,settings
), linked AS (
 INSERT INTO organizations_ext_organizationsocialapp (organization_id,social_app_id,is_public)
 SELECT $6,id,false FROM added RETURNING organization_id,social_app_id
)
SELECT ` + organizationProviderDocumentSQL + ` FROM added a
JOIN linked l ON l.social_app_id=a.id
JOIN organizations_ext_organization o ON o.id=l.organization_id`

func (p *portal) saveProvider(w http.ResponseWriter, r *http.Request, session browserSession, token string, input providerInput, form bool) {
	p.changeProvider(w, r, session, token, form, func(tx pgx.Tx, orgID int64, orgSlug string, reject func(int, string)) {
		p.writeProvider(w, r, tx, orgID, orgSlug, input, form, reject)
	})
}

func (p *portal) changeProvider(w http.ResponseWriter, r *http.Request, session browserSession, token string, form bool, change func(pgx.Tx, int64, string, func(int, string))) {
	reject := func(status int, message string) {
		if form {
			http.Error(w, message, status)
		} else {
			writeAPIError(w, status, message)
		}
	}
	if !p.loginTransportAllowed(r) {
		reject(403, "Provider changes require HTTPS")
		return
	}
	ctx := r.Context()
	tx, err := p.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		readError(w, r, "begin provider changes", err)
		return
	}
	defer tx.Rollback(ctx)
	id, slug := parseOrganizationSelector(r.PathValue("organization"))
	var authenticated, scoped bool
	var role int
	var orgID *int64
	var orgSlug *string
	err = tx.QueryRow(ctx, lockProviderOrganizationSQL, session.accountID, session.passwordVersion[:], token,
		organizationDetailTokenWriteScopes, id, slug, 2, organizationDetailScopeByRole[:]).Scan(&authenticated, &scoped, &role, &orgID, &orgSlug)
	switch {
	case err != nil:
		readError(w, r, "authorize provider changes", err)
		return
	case !authenticated:
		reject(401, "Unauthorized")
		return
	case !scoped:
		reject(403, "Permission denied")
		return
	case role < 0:
		reject(404, "Organization not found.")
		return
	case orgID == nil:
		reject(403, "forbidden")
		return
	}
	change(tx, *orgID, *orgSlug, reject)
}

func (p *portal) writeProvider(w http.ResponseWriter, r *http.Request, tx pgx.Tx, orgID int64, orgSlug string, input providerInput, form bool, reject func(int, string)) {
	ctx := r.Context()
	var err error
	var appID int64
	var previousIssuer string
	edit := r.PathValue("appID") != ""
	if edit {
		appID, err = strconv.ParseInt(r.PathValue("appID"), 10, 64)
		if err != nil || appID <= 0 {
			reject(404, "Provider not found")
			return
		}
		var provider string
		err = tx.QueryRow(ctx, `SELECT a.provider,COALESCE(a.settings->>'brand','openid_connect'),COALESCE(a.settings->>'server_url','')
            FROM socialaccount_socialapp a JOIN organizations_ext_organizationsocialapp l ON l.social_app_id=a.id
            WHERE l.organization_id=$1 AND a.id=$2 FOR UPDATE OF a,l`, orgID, appID).Scan(&provider, &input.brand, &previousIssuer)
		if errors.Is(err, pgx.ErrNoRows) {
			reject(404, "Provider not found")
			return
		}
		if err != nil {
			readError(w, r, "load sign-in provider", err)
			return
		}
		if provider != "openid_connect" {
			reject(400, "Only OpenID Connect providers can be edited")
			return
		}
		if input.brand != "google" {
			input.brand = "openid_connect"
		}
	}
	settings, code, message := input.settings(edit)
	if code != 0 {
		reject(code, message)
		return
	}
	// Do not forward an existing credential to a different identity provider.
	if edit && input.secret == "" && oidcIssuer(previousIssuer) != oidcIssuer(settings["server_url"]) {
		reject(400, "Enter a new client secret when changing the issuer.")
		return
	}
	var document json.RawMessage
	publicURL := strings.TrimRight(p.publicURL.String(), "/")
	if edit {
		err = tx.QueryRow(ctx, updateProviderSQL, input.name, input.client, input.secret, settings["server_url"], appID, orgID, publicURL).Scan(&document)
	} else {
		var count int
		err = tx.QueryRow(ctx, "SELECT count(*) FROM organizations_ext_organizationsocialapp WHERE organization_id=$1", orgID).Scan(&count)
		if err != nil {
			readError(w, r, "count organization providers", err)
			return
		}
		if count >= 10 {
			reject(400, "Maximum number of SSO providers reached")
			return
		}
		prefix := []rune(orgSlug)
		if len(prefix) > 150 {
			prefix = prefix[:150]
		}
		var providerID string
		for i := 0; i < 10; i++ {
			candidate := string(prefix) + "-" + hex.EncodeToString(randomBytes(3))
			var exists bool
			err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM socialaccount_socialapp WHERE provider_id=$1)", candidate).Scan(&exists)
			if err != nil {
				readError(w, r, "check provider ID", err)
				return
			}
			if !exists {
				providerID = candidate
				break
			}
		}
		if providerID == "" {
			reject(500, "Unable to generate a unique provider id")
			return
		}

		err = tx.QueryRow(ctx, insertProviderSQL, input.name, providerID, input.client, input.secret, settings, orgID, publicURL).Scan(&document)
	}
	if err != nil {
		readError(w, r, "save organization provider", err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		readError(w, r, "commit provider changes", err)
		return
	}
	if form {
		http.Redirect(w, r, "/"+url.PathEscape(orgSlug)+"/settings", http.StatusSeeOther)
		return
	}
	if !edit {
		w.WriteHeader(http.StatusCreated)
	}
	_ = json.NewEncoder(w).Encode(document)
}

const updateProviderSQL = `WITH changed AS (
 UPDATE socialaccount_socialapp a
 SET name=$1,client_id=$2,secret=COALESCE(NULLIF($3::text,''),a.secret),
 settings=CASE WHEN a.settings->>'brand'='google' THEN a.settings
 ELSE COALESCE(a.settings,'{}'::jsonb) || jsonb_build_object('server_url',$4::text) END
 FROM organizations_ext_organizationsocialapp l
 WHERE a.id=$5 AND l.social_app_id=a.id AND l.organization_id=$6
 RETURNING a.id,a.name,a.provider,a.provider_id,a.client_id,a.settings
)
SELECT ` + organizationProviderDocumentSQL + ` FROM changed a
JOIN organizations_ext_organization o ON o.id=$6`
