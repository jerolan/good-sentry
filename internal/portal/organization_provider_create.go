package portal

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
)

type providerInput struct {
	name, brand, client, secret, issuer string
}

func (p *portal) createProviderPage(w http.ResponseWriter, r *http.Request) {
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
	p.registerProvider(w, r, session, "", input, true)
}

func (p *portal) createProviderAPI(w http.ResponseWriter, r *http.Request) {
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
	p.registerProvider(w, r, session, token, input, false)
}

func (input providerInput) settings() (map[string]string, int, string) {
	if input.name == "" || input.client == "" || input.secret == "" || !validAPIText(input.name, 40) ||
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

func (p *portal) registerProvider(w http.ResponseWriter, r *http.Request, session browserSession, token string, input providerInput, form bool) {
	reject := func(status int, message string) {
		if form {
			http.Error(w, message, status)
		} else {
			writeAPIError(w, status, message)
		}
	}
	if !p.loginTransportAllowed(r) {
		reject(403, "Provider registration requires HTTPS")
		return
	}
	ctx := r.Context()
	tx, err := p.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		readError(w, r, "begin provider registration", err)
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
		readError(w, r, "authorize provider registration", err)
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
	settings, code, message := input.settings()
	if code != 0 {
		reject(code, message)
		return
	}
	var count int
	err = tx.QueryRow(ctx, "SELECT count(*) FROM organizations_ext_organizationsocialapp WHERE organization_id=$1", *orgID).Scan(&count)
	if err != nil {
		readError(w, r, "count organization providers", err)
		return
	}
	if count >= 10 {
		reject(400, "Maximum number of SSO providers reached")
		return
	}
	prefix := []rune(*orgSlug)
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
	var document json.RawMessage
	err = tx.QueryRow(ctx, insertProviderSQL, input.name, providerID, input.client, input.secret, settings, *orgID, strings.TrimRight(p.publicURL.String(), "/")).Scan(&document)
	if err != nil {
		readError(w, r, "register organization provider", err)
		return
	}
	if err = tx.Commit(ctx); err != nil {
		readError(w, r, "commit provider registration", err)
		return
	}
	if form {
		http.Redirect(w, r, "/"+url.PathEscape(*orgSlug)+"/settings", http.StatusSeeOther)
		return
	}
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(document)
}
