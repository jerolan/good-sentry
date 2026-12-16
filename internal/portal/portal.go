package portal

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const portalContentSecurityPolicy = "default-src 'none'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"

//go:embed templates/portal.html templates/signin-totp.html templates/signin-security-key.html
var templateFiles embed.FS

//go:embed templates/app.css
var stylesheet []byte

//go:embed templates/organization-navigation.js
var organizationNavigationScript []byte

//go:embed templates/frame-order.js
var frameOrderScript []byte

var views = template.Must(template.New("portal").Funcs(template.FuncMap{
	"requestDisplayValue": requestDisplayValue,
	"prettyJSON": func(data json.RawMessage) string {
		var out bytes.Buffer
		if json.Indent(&out, data, "", "  ") == nil {
			return out.String()
		}
		return string(data)
	},
}).ParseFS(templateFiles, "templates/portal.html", "templates/signin-totp.html", "templates/signin-security-key.html"))

type projectEditor interface {
	canEditProject(context.Context, int64) (bool, error)
	setEnvironmentHidden(context.Context, int64, int64, bool) error
	hasProjectOperatorMembership(context.Context, int64) (bool, error)
	createRelease(context.Context, int64, releaseRegistration) error
	editRelease(context.Context, int64, string, string, *time.Time) error
	createDeployment(context.Context, int64, string, releaseDeployment) error
	setReleaseCommits(context.Context, int64, string, releaseCommitList) error
	canRegisterRepository(context.Context, int64) (bool, error)
	createRepository(context.Context, int64, repository) error
	setIssueStatus(context.Context, int64, int64, issueStatus) error
	resolveIssueInRelease(context.Context, int64, int64, string) error
	setIssueTeam(context.Context, int64, int64, int64) error
	addIssueComment(context.Context, int64, int64, string) error
	changeIssueComment(context.Context, int64, int64, int64, *string) error
}

// AccountConfig controls account registration, organization creation and verified invitations.
type AccountConfig struct {
	PrivateOIDCOrigin           string
	TrustedEmailIssuer          string
	Email                       AccountEmailConfig
	RegistrationEnabled         bool
	SocialRegistrationEnabled   bool
	OrganizationCreationEnabled bool
	InviteRequiresVerified      bool
}

type portal struct {
	privateOIDCOrigin  string
	trustedEmailIssuer string
	eventStore
	projectManager     projectManager
	projectEditor      projectEditor
	db                 *pgxpool.Pool
	sessions           *sessionRegistry
	sharedAccounts     *postgresStore
	heartbeatMail      *HeartbeatMail
	activeHTTP         *ActiveHTTPWorker
	alertWebhookClient *http.Client
	loginTransport     LoginTransport
	emailConfirmKey    *[sha256.Size]byte
	djangoTokenKey     *[sha256.Size]byte
	recoveryAttempts   passwordRecoveryLimiter
	inviteAttempts     organizationInviteLimiter
	verifyInviter      bool
	accountEmailSMTP   *AccountEmailSMTP
	allowSignup        bool
	allowSocialSignup  bool
	allowOrgCreate     bool
	ingestLimits       IngestLimits
	otlpLogs           OTLPLogConfig
	logArchive         *logArchive
	publicURL          url.URL
	operator           [32]byte
	password           [32]byte
}

// New serves the authenticated operator portal and public SDK ingestion endpoint.
func New(db *pgxpool.Pool, publicURL url.URL, user, password string, operatorEmail string, loginTransport LoginTransport, scrubPolicy EventScrubPolicy, ingestLimits IngestLimits, accounts AccountConfig, otlpLogs OTLPLogConfig, logArchiveDir, sourceMapBlobDir string, sourceMapUploads bool, activeHTTP *ActiveHTTPWorker, heartbeatMail *HeartbeatMail) http.Handler {
	p := &portal{
		db:                 db,
		heartbeatMail:      heartbeatMail,
		activeHTTP:         activeHTTP,
		alertWebhookClient: newProjectAlertWebhookClient(),
		sessions:           newSessionRegistry(),
		loginTransport:     loginTransport,
		ingestLimits:       ingestLimits,
		otlpLogs:           otlpLogs,
		publicURL:          publicURL,
		operator:           sha256.Sum256([]byte(user)),
		password:           sha256.Sum256([]byte(password)),
	}
	return p.routes(operatorEmail, scrubPolicy, accounts, logArchiveDir, sourceMapBlobDir, sourceMapUploads)
}

func (p *portal) routes(operatorEmail string, scrubPolicy EventScrubPolicy, accounts AccountConfig, logArchiveDir, sourceMapBlobDir string, sourceMapUploads bool) http.Handler {
	db, publicURL := p.db, p.publicURL
	operator := http.NewServeMux()
	mux := http.NewServeMux()
	organizationPages := http.NewServeMux()
	crossOrigin := http.NewCrossOriginProtection()
	shared := &postgresStore{db: db, operatorEmail: strings.TrimSpace(operatorEmail), scrubPolicy: scrubPolicy}
	p.eventStore = shared
	if sourceMapBlobDir != "" {
		shared.browserSourceMaps = &browserSourceMaps{blobDir: sourceMapBlobDir, slots: make(chan struct{}, 2)}
	}
	p.sharedAccounts = shared
	if logArchiveDir != "" {
		p.logArchive = &logArchive{root: logArchiveDir, slots: make(chan struct{}, 2)}
	}
	if sourceMapUploads && sourceMapBlobDir != "" {
		shared.artifactUploads = &artifactUploads{blobDir: sourceMapBlobDir, publicURL: publicURL, slot: make(chan struct{}, 1)}
		chunks := "/api/0/organizations/{organization}/chunk-upload"
		assemble := "/api/0/organizations/{organization}/artifactbundle/assemble"
		mux.HandleFunc("GET "+chunks, shared.artifactUploadInfo)
		mux.HandleFunc("GET "+chunks+"/{$}", shared.artifactUploadInfo)
		mux.HandleFunc("POST "+chunks, shared.uploadArtifactChunk)
		mux.HandleFunc("POST "+chunks+"/{$}", shared.uploadArtifactChunk)
		mux.HandleFunc("POST "+assemble, shared.assembleArtifactBundle)
		mux.HandleFunc("POST "+assemble+"/{$}", shared.assembleArtifactBundle)
	}
	mux.HandleFunc("POST /v1/logs", p.ingestOTLPLogs)
	mux.HandleFunc("POST /v1/logs/{$}", p.ingestOTLPLogs)
	mux.Handle("POST "+totpSignInPath, crossOrigin.Handler(http.HandlerFunc(p.submitTOTPSignIn)))
	mux.HandleFunc("GET "+accountWebAuthnSignInPath, p.beginSecurityKeyChallenge)
	mux.Handle("POST "+accountWebAuthnSignInPath, crossOrigin.Handler(http.HandlerFunc(p.completeSecurityKeyChallenge)))
	mux.HandleFunc("GET "+accountPasskeySignInPath, p.beginAccountPasskeySignIn)
	mux.Handle("POST "+accountPasskeySignInPath, crossOrigin.Handler(http.HandlerFunc(p.completeAccountPasskeySignIn)))
	mux.HandleFunc("GET /account-webauthn-signin.js", serveSecurityKeySignInScript)
	mux.HandleFunc("GET /account-security-key-setup.js", serveAccountSecurityKeySetupScript)
	mux.HandleFunc("GET /account-security-key-removal.js", serveAccountSecurityKeyRemovalScript)
	mux.HandleFunc("GET /_allauth/browser/v1/account/providers", p.accountProviders)
	mux.HandleFunc("GET "+browserSessionPath, p.browserAuthSession)
	mux.Handle("DELETE "+browserSessionPath, crossOrigin.Handler(http.HandlerFunc(p.browserAuthSession)))
	mux.Handle("POST "+browserLoginPath, crossOrigin.Handler(http.HandlerFunc(p.browserPasswordLogin)))
	mux.Handle("POST "+browserFactorPath, crossOrigin.Handler(http.HandlerFunc(p.browserTOTPLogin)))
	mux.HandleFunc("GET "+accountAuthenticatorsPath, p.accountAuthenticators)
	mux.HandleFunc("GET "+accountWebAuthnRegistrationPath, p.beginSecurityKeyRegistration)
	mux.Handle("POST "+accountWebAuthnRegistrationPath, crossOrigin.Handler(http.HandlerFunc(p.completeSecurityKeyRegistration)))
	mux.Handle("DELETE "+accountWebAuthnRegistrationPath, crossOrigin.Handler(http.HandlerFunc(p.removeAccountSecurityKeys)))
	mux.Handle("PUT "+accountWebAuthnRegistrationPath, crossOrigin.Handler(http.HandlerFunc(p.renameAccountSecurityKey)))
	mux.HandleFunc("GET "+accountRecoveryCodesPath, p.accountRecoveryCodes)
	mux.Handle("POST "+accountRecoveryCodesPath, crossOrigin.Handler(http.HandlerFunc(p.rotateAccountRecoveryCodes)))
	mux.HandleFunc("GET "+accountRecoverySetupPath, p.accountRecoverySetup)
	mux.Handle("POST "+accountRecoverySetupPath, crossOrigin.Handler(http.HandlerFunc(p.accountRecoverySetup)))
	mux.HandleFunc("GET "+accountTOTPEnrollmentPath, p.inspectTOTPEnrollment)
	mux.HandleFunc("GET "+accountMFAProfilePath+"/setup-preview", p.inspectTOTPSetup)
	mux.Handle("POST "+accountTOTPEnrollmentPath, crossOrigin.Handler(http.HandlerFunc(p.activateAccountTOTP)))
	mux.Handle("DELETE "+accountTOTPEnrollmentPath, crossOrigin.Handler(http.HandlerFunc(p.removeAccountTOTP)))
	p.allowSignup = accounts.RegistrationEnabled
	p.allowSocialSignup = accounts.SocialRegistrationEnabled
	p.allowOrgCreate = accounts.OrganizationCreationEnabled
	p.privateOIDCOrigin = accounts.PrivateOIDCOrigin
	p.trustedEmailIssuer = accounts.TrustedEmailIssuer
	mux.Handle("POST "+accountSignupPath, crossOrigin.Handler(http.HandlerFunc(p.signupAccount)))
	mux.HandleFunc("GET "+accountSignupPortalPath, p.showAccountSignup)
	mux.Handle("POST "+accountSignupPortalPath, crossOrigin.Handler(http.HandlerFunc(p.submitAccountSignup)))
	if accounts.Email.SigningSecret != "" {
		key := sha256.Sum256([]byte("accountsigner" + accounts.Email.SigningSecret))
		p.emailConfirmKey = &key
		accountKey := sha256.Sum256([]byte(djangoAccountTokenKeySalt + accounts.Email.SigningSecret))
		p.djangoTokenKey = &accountKey
	}
	p.accountEmailSMTP = accounts.Email.SMTP
	p.verifyInviter = accounts.InviteRequiresVerified
	mux.HandleFunc("GET "+emailVerificationPath, p.inspectEmailVerification)
	mux.Handle("POST "+emailVerificationPath, crossOrigin.Handler(http.HandlerFunc(p.verifyEmail)))
	mux.Handle("POST "+accountPasswordChangePath, crossOrigin.Handler(http.HandlerFunc(p.changeAccountPasswordAPI)))
	mux.Handle("POST "+accountPasswordResetRequestPath, crossOrigin.Handler(http.HandlerFunc(p.requestPasswordReset)))
	mux.HandleFunc("GET "+accountPasswordRecoveryPortalPath, p.showPasswordRecoveryRequest)
	mux.Handle("POST "+accountPasswordRecoveryPortalPath, crossOrigin.Handler(http.HandlerFunc(p.submitPasswordRecoveryRequest)))
	mux.HandleFunc("GET "+accountPasswordResetPath, p.inspectPasswordReset)
	mux.Handle("POST "+accountPasswordResetPath, crossOrigin.Handler(http.HandlerFunc(p.resetAccountPassword)))
	mux.HandleFunc("GET "+accountPasswordResetPortalPath+"/{key}", p.showPasswordReset)
	mux.Handle("POST "+accountPasswordResetPortalPath, crossOrigin.Handler(http.HandlerFunc(p.submitPasswordReset)))
	mux.HandleFunc("GET "+accountProfileEmailConfirmationPath+"/{key}/{$}", p.showAccountEmailConfirmation)
	mux.HandleFunc("GET "+accountProfileEmailConfirmationPath, p.showAccountEmailConfirmation)
	mux.Handle("POST "+accountProfileEmailConfirmationPath, crossOrigin.Handler(http.HandlerFunc(p.confirmAccountProfileEmail)))
	mux.HandleFunc("GET /account-email-confirmation.js", serveAccountEmailConfirmationScript)
	operator.HandleFunc("GET /api/0/api-tokens/{$}", p.accountTokenCatalog)
	mux.HandleFunc("GET /api/0/users/{user}/{$}", p.accountProfileAPI)
	mux.HandleFunc("GET "+accountNotificationDefaultPath, p.accountNotificationDefaultAPI)
	mux.HandleFunc("GET "+accountProjectAlertPreferencesPath, p.accountProjectAlertPreferencesAPI)
	mux.Handle("PUT "+accountProjectAlertPreferencesPath, crossOrigin.Handler(http.HandlerFunc(p.changeAccountProjectAlertPreferenceAPI)))
	mux.Handle("PUT "+accountNotificationDefaultPath, crossOrigin.Handler(http.HandlerFunc(p.accountNotificationDefaultAPI)))
	mux.HandleFunc("GET /api/0/users/{user}/emails/{$}", p.accountEmailAddressesAPI)
	mux.Handle("POST /api/0/users/{user}/emails/{$}", crossOrigin.Handler(http.HandlerFunc(p.addAccountEmailAPI)))
	mux.Handle("PUT /api/0/users/{user}/emails/{$}", crossOrigin.Handler(http.HandlerFunc(p.setPrimaryAccountEmailAPI)))
	mux.Handle("POST /api/0/users/{user}/emails/confirm/{$}", crossOrigin.Handler(http.HandlerFunc(p.resendAccountEmailConfirmationAPI)))
	mux.Handle("DELETE /api/0/users/{user}/emails/{$}", crossOrigin.Handler(http.HandlerFunc(p.removeAccountEmailAPI)))
	operator.HandleFunc("GET "+accountProfilePortalPath, p.accountProfilePage)
	operator.HandleFunc("GET "+accountMFAProfilePath, p.accountMFAProfile)
	mux.HandleFunc("GET /account-recovery-actions.js", serveAccountRecoveryActionsScript)
	mux.HandleFunc("GET /account-totp-setup.js", serveAccountTOTPSetupScript)
	operator.HandleFunc("GET "+accountNotificationsPortalPath, p.accountNotificationsPage)
	mux.Handle("POST "+accountNotificationsPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.accountNotificationsPage), true)))
	mux.Handle("POST "+accountProjectAlertsPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.changeAccountProjectAlertPreferencePortal), true)))
	mux.Handle("POST "+accountProfilePortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.accountProfilePage), true)))
	mux.Handle("POST "+accountProfileTimeZonePath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.updateAccountProfileTimeZone), true)))
	mux.Handle("POST "+accountProfileThemePath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.updateAccountProfileTheme), true)))
	mux.Handle("POST "+accountProfilePasswordPath, crossOrigin.Handler(http.HandlerFunc(p.changeAccountProfilePassword)))
	mux.Handle("POST "+accountProfileEmailAddPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.addAccountProfileEmail), true)))
	mux.Handle("POST "+accountProfileEmailResendPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.resendAccountProfileEmail), true)))
	mux.Handle("POST "+accountProfileEmailPrimaryPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.setPrimaryAccountProfileEmail), true)))
	mux.Handle("POST "+accountProfileEmailRemovePath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.removeAccountProfileEmail), true)))
	mux.HandleFunc("GET /account-profile-time-zone.js", serveAccountProfileTimeZoneScript)
	mux.Handle("PUT /api/0/users/{user}/{$}", crossOrigin.Handler(http.HandlerFunc(p.updateAccountProfileAPI)))
	operator.HandleFunc("GET "+accountTokenPortalPath, p.accountTokensPage)
	operator.HandleFunc("GET "+accountTokenPortalPath+"/{token}", p.accountTokenValuePage)
	operator.HandleFunc("GET "+accountTokenPortalFormPath, p.accountTokenCreateForm)
	operator.HandleFunc("GET "+accountTokenPortalRevokePath, p.accountTokenRevokePage)
	mux.Handle("POST "+accountTokenPortalRevokePath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.accountTokenRevokePage), true)))
	mux.Handle("POST "+accountTokenPortalFormPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.accountTokenCreateForm), true)))
	mux.HandleFunc("GET /account-token-actions.js", serveAccountTokenActionsScript)
	mux.Handle("POST /api/0/api-tokens/{$}", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.createAccountToken), true)))
	mux.Handle("DELETE /api/0/api-tokens/{token}/{$}", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.revokeAccountToken), true)))
	mux.HandleFunc("GET /api/0/projects/{organization}/{project}/{$}", p.projectAPI)
	mux.Handle("PUT /api/0/projects/{organization}/{project}/{$}", crossOrigin.Handler(http.HandlerFunc(p.projectAPI)))
	mux.Handle("DELETE /api/0/projects/{organization}/{project}/{$}", crossOrigin.Handler(http.HandlerFunc(p.deleteProjectAPI)))
	mux.Handle("POST /api/0/projects/{organization}/{project}/teams/{team}/{$}", crossOrigin.Handler(http.HandlerFunc(p.projectTeamAPI)))
	mux.Handle("DELETE /api/0/projects/{organization}/{project}/teams/{team}/{$}", crossOrigin.Handler(http.HandlerFunc(p.projectTeamAPI)))
	mux.HandleFunc("GET /api/0/projects/{organization}/{project}/teams/{$}", p.projectTeamCatalogAPI)
	mux.HandleFunc("GET /api/0/projects/{organization}/{project}/environments/{$}", p.environmentCatalogAPI)
	mux.HandleFunc("PUT /api/0/projects/{organization}/{project}/environments/{environment}/{$}", p.updateProjectEnvironmentAPI)
	mux.HandleFunc("GET "+organizationTeamDetailPath, p.organizationTeamDetailAPI)
	mux.Handle("PUT "+organizationTeamDetailPath, crossOrigin.Handler(http.HandlerFunc(p.organizationTeamRenameAPI)))
	mux.Handle("DELETE "+organizationTeamDetailPath, crossOrigin.Handler(http.HandlerFunc(p.organizationTeamDeleteAPI)))
	teamMembership := crossOrigin.Handler(http.HandlerFunc(p.organizationTeamMembershipAPI))
	mux.Handle("POST "+organizationTeamMembershipPath, teamMembership)
	mux.Handle("DELETE "+organizationTeamMembershipPath, teamMembership)
	mux.HandleFunc("GET /api/0/teams/{organization}/{team}/projects/{$}", p.projectCatalogAPI)
	mux.Handle("POST /api/0/teams/{organization}/{team}/projects/{$}", crossOrigin.Handler(http.HandlerFunc(p.createTeamProjectAPI)))
	mux.HandleFunc("GET /api/0/organizations/{organization}/projects/{$}", p.projectCatalogAPI)
	mux.HandleFunc("GET /api/0/organizations/{$}", p.organizationCatalogAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/repos/{$}", p.repositoryCatalogAPI)
	mux.Handle("POST /api/0/organizations/{organization}/repos/{$}", crossOrigin.Handler(http.HandlerFunc(p.createRepositoryAPI)))
	mux.Handle("POST /api/0/organizations/{organization}/social-apps/{$}", crossOrigin.Handler(http.HandlerFunc(p.saveProviderAPI)))
	mux.Handle("PUT /api/0/organizations/{organization}/social-apps/{appID}/{$}", crossOrigin.Handler(http.HandlerFunc(p.saveProviderAPI)))
	mux.Handle("DELETE /api/0/organizations/{organization}/social-apps/{appID}/{$}", crossOrigin.Handler(http.HandlerFunc(p.removeProviderAPI)))
	mux.Handle("POST /{organization}/settings/social-apps", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.saveProviderPage), true)))
	mux.Handle("POST /{organization}/settings/social-apps/{appID}", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.saveProviderPage), true)))
	mux.Handle("POST /{organization}/settings/social-apps/{appID}/remove", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.removeProviderPage), true)))
	mux.HandleFunc("GET /api/0/organizations/{organization}/social-apps/{$}", p.organizationProvidersAPI)
	mux.HandleFunc("GET "+organizationDetailPath, p.organizationDetailAPI)
	mux.HandleFunc("GET "+organizationMonitorDetailPath, p.organizationMonitorDetailAPI)
	mux.Handle("PUT "+organizationMonitorDetailPath, crossOrigin.Handler(http.HandlerFunc(p.organizationMonitorUpdateAPI)))
	mux.Handle("DELETE "+organizationMonitorDetailPath, crossOrigin.Handler(http.HandlerFunc(p.organizationMonitorRemovalAPI)))
	mux.HandleFunc("GET "+organizationMonitorChecksPath, p.organizationMonitorChecksAPI)
	mux.Handle("POST "+organizationMonitorCreatePath, crossOrigin.Handler(http.HandlerFunc(p.organizationMonitorCreateAPI)))
	mux.HandleFunc("GET "+organizationMonitorCreatePath, p.organizationMonitorCatalogAPI)
	mux.HandleFunc("POST "+organizationHeartbeatCheckinPath, p.organizationHeartbeatCheckinAPI)
	mux.HandleFunc("GET "+publicStatusPagePath, p.showPublicStatusPage)
	mux.Handle("POST "+statusPageCreatePath, crossOrigin.Handler(http.HandlerFunc(p.createStatusPageAPI)))
	mux.HandleFunc("GET "+statusPageCreatePath, p.statusPageCatalogAPI)
	mux.Handle("GET "+statusPageAdminIndexPath, p.authenticate(http.HandlerFunc(p.showStatusPageAdminList), false))
	mux.Handle("GET "+statusPageAdminListPath+"{$}", p.authenticate(http.HandlerFunc(p.showStatusPageAdminList), false))
	mux.Handle("GET "+statusPageAdminEditPath, p.authenticate(http.HandlerFunc(p.showStatusPageAdminEditor), false))
	mux.Handle("POST "+statusPageAdminEditPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.saveStatusPageAdminEditor), true)))
	mux.Handle("PUT "+organizationDetailPath, crossOrigin.Handler(http.HandlerFunc(p.organizationDetailAPI)))
	mux.HandleFunc("GET /api/0/organizations/{organization}/members/{$}", p.organizationMemberCatalogAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/teams/{$}", p.organizationTeamCatalogAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/environments/{$}", p.environmentCatalogAPI)
	for _, section := range []string{"projects", "settings/projects"} {
		handler := p.authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p.organizationProjects(w, r, section)
		}), false)
		path := "GET /{organization}/" + section
		organizationPages.Handle(path, handler)
		organizationPages.Handle(path+"/{$}", handler)
	}
	projectSettings := p.authenticate(http.HandlerFunc(p.organizationProjectSettings), false)
	organizationPages.Handle("GET /{organization}/settings/projects/{project}", projectSettings)
	organizationPages.Handle("GET /{organization}/settings/projects/{project}/{$}", projectSettings)
	organizationPages.Handle("GET "+organizationTeamsPortalPath, p.authenticate(http.HandlerFunc(p.showOrganizationTeams), false))
	organizationPages.Handle("GET "+organizationTeamCreatePortalPath, p.authenticate(http.HandlerFunc(p.organizationTeamCreatePortal), false))
	organizationPages.Handle("GET "+organizationTeamMembersPortalPath, p.authenticate(http.HandlerFunc(p.showOrganizationTeamMembers), false))
	mux.Handle("POST "+organizationTeamMembersPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.addOrganizationTeamMemberFromRoster), true)))
	organizationPages.Handle("GET "+organizationTeamRemoveMemberPortalPath, p.authenticate(http.HandlerFunc(p.organizationTeamRemoveMemberPortal), false))
	mux.Handle("POST "+organizationTeamRemoveMemberPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationTeamRemoveMemberPortal), true)))
	organizationPages.Handle("GET "+organizationTeamProjectsPortalPath, p.authenticate(http.HandlerFunc(p.showOrganizationTeamProjects), false))
	mux.Handle("POST "+organizationTeamProjectsPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.showOrganizationTeamProjects), true)))
	organizationPages.Handle("GET "+organizationTeamProjectRemovePortalPath, p.authenticate(http.HandlerFunc(p.organizationTeamProjectRemovePortal), false))
	mux.Handle("POST "+organizationTeamProjectRemovePortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationTeamProjectRemovePortal), true)))
	organizationPages.Handle("GET "+organizationTeamSettingsPortalPath, p.authenticate(http.HandlerFunc(p.showOrganizationTeamSettings), false))
	mux.Handle("POST "+organizationTeamSettingsPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.showOrganizationTeamSettings), true)))
	organizationPages.Handle("GET "+organizationTeamDeletePortalPath, p.authenticate(http.HandlerFunc(p.organizationTeamDeletePortal), false))
	mux.Handle("POST "+organizationTeamDeletePortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationTeamDeletePortal), true)))
	mux.HandleFunc("GET "+organizationTeamSlugEditorPath, serveOrganizationTeamSlugEditorScript)
	mux.Handle("POST "+organizationTeamCreatePortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationTeamCreatePortal), true)))
	mux.Handle("POST "+organizationTeamJoinPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.joinOrganizationTeamFromDirectory), true)))
	organizationPages.Handle("GET "+organizationTeamLeavePortalPath, p.authenticate(http.HandlerFunc(p.organizationTeamLeavePortal), false))
	mux.Handle("POST "+organizationTeamLeavePortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationTeamLeavePortal), true)))
	organizationPages.Handle("GET "+organizationTeamRosterLeavePortalPath, p.authenticate(http.HandlerFunc(p.organizationTeamRosterLeavePortal), false))
	mux.Handle("POST "+organizationTeamRosterLeavePortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationTeamRosterLeavePortal), true)))
	mux.Handle("POST /api/0/organizations/{organization}/teams/{$}", crossOrigin.Handler(http.HandlerFunc(p.organizationTeamCreateAPI)))
	mux.Handle("GET "+organizationSettingsPortalPath, p.authenticate(http.HandlerFunc(p.organizationSettings), false))
	mux.Handle("POST "+organizationSettingsPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationSettings), true)))
	operator.HandleFunc("GET /{organization}/settings/members", p.showOrganizationMembers)
	operator.HandleFunc("GET "+organizationMemberPortalPath, p.showOrganizationMember)
	operator.HandleFunc("GET "+organizationTransferOwnerPortalPath, p.organizationTransferOwnerPortal)
	mux.Handle("POST "+organizationTransferOwnerPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationTransferOwnerPortal), true)))
	operator.HandleFunc("GET "+organizationMemberRemovePortalPath, p.organizationMemberRemovePortal)
	operator.HandleFunc("GET "+organizationMemberLeavePortalPath, p.organizationMemberLeavePortal)
	operator.HandleFunc("GET "+organizationInviteRevokePortalPath, p.organizationInviteRevokePortal)
	mux.Handle("POST "+organizationInviteRevokePortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationInviteRevokePortal), true)))
	mux.Handle("POST "+organizationMemberLeavePortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationMemberLeavePortal), true)))
	mux.Handle("POST "+organizationMemberRemovePortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationMemberRemovePortal), true)))
	mux.Handle("POST "+organizationMemberPortalPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.showOrganizationMember), true)))
	operator.HandleFunc("GET "+organizationInviteFormPath, p.organizationInviteFormPage)
	mux.Handle("POST "+organizationInviteFormPath, crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.organizationInviteFormPage), true)))
	mux.Handle("POST /api/0/organizations/{organization}/members/{$}", crossOrigin.Handler(http.HandlerFunc(p.issueOrganizationInvite)))
	mux.HandleFunc("GET /api/0/teams/{organization}/{team}/members/{$}", p.organizationMemberCatalogAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/members/{member}/{$}", p.organizationMemberDetailAPI)
	mux.Handle("PUT /api/0/organizations/{organization}/members/{member}/{$}", crossOrigin.Handler(http.HandlerFunc(p.changeOrganizationMemberRoleAPI)))
	mux.Handle("POST "+organizationTransferOwnerAPIPath, crossOrigin.Handler(http.HandlerFunc(p.transferOrganizationOwnerAPI)))
	mux.Handle("DELETE /api/0/organizations/{organization}/members/{member}/{$}", crossOrigin.Handler(http.HandlerFunc(p.removeOrganizationMemberAPI)))
	mux.HandleFunc("GET "+organizationInvitePath, p.inspectOrganizationInvite)
	mux.Handle("POST "+organizationInvitePath, crossOrigin.Handler(http.HandlerFunc(p.acceptOrganizationInvite)))
	mux.HandleFunc("GET "+organizationInvitePortalPath, p.showOrganizationInvite)
	mux.HandleFunc("GET "+organizationInvitePortalPath+"/{member}/{token}", p.showOrganizationInvite)
	mux.HandleFunc("GET "+organizationInvitePortalPath+"/{member}/{token}/{$}", p.showOrganizationInvite)
	mux.Handle("POST "+organizationInvitePortalPath, crossOrigin.Handler(http.HandlerFunc(p.submitOrganizationInvite)))
	mux.Handle("POST /api/0/organizations/{$}", crossOrigin.Handler(http.HandlerFunc(p.createOrganizationAPI)))
	mux.HandleFunc("GET "+organizationCreatePortalPath, p.showOrganizationCreate)
	mux.Handle("POST "+organizationCreatePortalPath, crossOrigin.Handler(http.HandlerFunc(p.submitOrganizationCreate)))
	mux.HandleFunc("GET /api/0/projects/{$}", p.projectCatalogAPI)
	mux.HandleFunc("GET /api/0/projects/{organization}/{project}/keys/{key}/{$}", p.projectKeyAPI)
	mux.Handle("DELETE /api/0/projects/{organization}/{project}/keys/{key}/{$}", crossOrigin.Handler(http.HandlerFunc(p.projectKeyAPI)))
	mux.HandleFunc("GET /api/0/projects/{organization}/{project}/keys/{$}", p.projectKeyCatalogAPI)
	mux.Handle("POST /api/0/projects/{organization}/{project}/keys/{$}", crossOrigin.Handler(http.HandlerFunc(p.projectKeyAPI)))
	mux.HandleFunc("GET "+projectEventDetailPath, p.projectEventDetailAPI)
	mux.HandleFunc("GET "+projectAlertCatalogPath, p.projectAlertCatalogAPI)
	mux.Handle("POST "+projectAlertCatalogPath, crossOrigin.Handler(http.HandlerFunc(p.createProjectAlertAPI)))
	mux.Handle("POST "+projectAlertTestPath, crossOrigin.Handler(http.HandlerFunc(p.testProjectAlertAPI)))
	mux.Handle("PUT "+projectAlertDetailPath, crossOrigin.Handler(http.HandlerFunc(p.editProjectAlertAPI)))
	mux.Handle("DELETE "+projectAlertDetailPath, crossOrigin.Handler(http.HandlerFunc(p.deleteProjectAlertAPI)))
	mux.HandleFunc("GET "+projectEventListPath, p.eventListAPI)
	mux.HandleFunc("GET "+issueEventListPath, p.eventListAPI)
	mux.HandleFunc("GET "+organizationIssueEventListPath, p.eventListAPI)
	mux.HandleFunc("GET "+issueRecordDetailPath, p.issueRecordDetailAPI)
	mux.HandleFunc("GET "+organizationIssueRecordDetailPath, p.issueRecordDetailAPI)
	mux.Handle("POST /projects/{project}/issues/delete-selected", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.deleteSelectedProjectIssues), true)))
	mux.Handle("POST /projects/{project}/issues/{issue}/triage/status", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.changeAccountIssueStatus), true)))
	mux.Handle("POST "+issueDiscussionCommentPath, crossOrigin.Handler(p.authenticate(p.accountIssueCommentAction(p.addIssueComment), true)))
	mux.Handle("POST "+issueDiscussionCommentPath+"/{comment}/edit", crossOrigin.Handler(p.authenticate(p.accountIssueCommentAction(p.editIssueComment), true)))
	mux.Handle("POST "+issueDiscussionCommentPath+"/{comment}/delete", crossOrigin.Handler(p.authenticate(p.accountIssueCommentAction(p.deleteIssueComment), true)))
	mux.HandleFunc("GET /api/0/issues/{issue}/user-reports/{$}", p.issueUserReportsAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/issues/{issue}/user-reports/{$}", p.issueUserReportsAPI)
	mux.HandleFunc("GET "+organizationIssueShortPath, p.organizationIssueShortAPI)
	mux.Handle("PUT "+issueRecordDetailPath, crossOrigin.Handler(http.HandlerFunc(p.issueRecordUpdateAPI)))
	mux.Handle("PUT "+organizationIssueRecordDetailPath, crossOrigin.Handler(http.HandlerFunc(p.issueRecordUpdateAPI)))
	mux.HandleFunc("GET "+issueCommitListPath, p.issueCommitListAPI)
	mux.HandleFunc("GET "+organizationIssueCommitListPath, p.issueCommitListAPI)
	mux.HandleFunc("GET "+issueLatestEventPath, p.issueEventDetailAPI)
	mux.HandleFunc("GET "+organizationIssueLatestEventPath, p.issueEventDetailAPI)
	mux.HandleFunc("GET "+issueEventDetailPath, p.issueEventDetailAPI)
	mux.HandleFunc("GET "+organizationIssueEventDetailPath, p.issueEventDetailAPI)
	mux.HandleFunc("GET "+issueEventJSONPath, p.issueEventJSONAPI)
	mux.HandleFunc("GET "+issueHashListPath, p.issueHashListAPI)
	mux.Handle("DELETE "+issueHashListPath, crossOrigin.Handler(http.HandlerFunc(p.issueHashRemoveAPI)))
	mux.HandleFunc("GET "+projectIssueBulkStatusPath, p.projectIssueListAPI)
	mux.HandleFunc("GET "+organizationIssueListPath, p.organizationIssueListAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/stats_v2/{$}", p.projectStatsAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/issues-stats/{$}", p.organizationIssueStatsAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/span-groups/{$}", p.organizationSpanGroupsAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/n-plus-one/{$}", p.organizationSpanGroupsAPI)
	mux.HandleFunc("GET "+transactionGroupsPath+"{$}", p.transactionGroupAPI)
	mux.HandleFunc("GET "+transactionGroupsPath+"{group}/{$}", p.transactionGroupAPI)
	mux.HandleFunc("GET "+transactionGroupsPath+"{group}/spans/{$}", p.transactionAnalyticsAPI)
	mux.HandleFunc("GET "+transactionGroupsPath+"{group}/trend/{$}", p.transactionAnalyticsAPI)
	mux.Handle("PUT "+organizationIssueListPath, crossOrigin.Handler(http.HandlerFunc(p.organizationIssueBulkAPI)))
	mux.HandleFunc("GET "+organizationIssueMergeScriptPath, serveOrganizationIssueMergeScript)
	mux.HandleFunc("GET "+organizationLogDetailPath, p.organizationLogDetailAPI)
	organizationPages.Handle("GET /{organization}/uptime-monitors/{monitor}", p.authenticate(http.HandlerFunc(p.showMonitorStatus), false))
	issueLink := p.authenticate(http.HandlerFunc(p.showOrganizationIssueLink), false)
	organizationPages.Handle("GET "+organizationIssueLinkPath, issueLink)
	organizationPages.Handle("GET "+organizationIssueLinkPath+"/{$}", issueLink)
	organizationPages.Handle("GET "+organizationLogsPortalPath, p.authenticate(http.HandlerFunc(p.showOrganizationLogs), false))
	organizationPages.Handle("GET "+organizationLogsPortalPath+"/{$}", p.authenticate(http.HandlerFunc(p.showOrganizationLogs), false))
	mux.HandleFunc("GET "+organizationLogsScriptPath, serveOrganizationLogsScript)
	performance := p.authenticate(http.HandlerFunc(p.showPerformance), false)
	for _, route := range []string{"/{organization}/performance", "/{organization}/performance/transaction-groups", "/{organization}/performance/transaction-groups/{group}"} {
		organizationPages.Handle("GET "+route, performance)
		organizationPages.Handle("GET "+route+"/{$}", performance)
	}
	mux.HandleFunc("GET /organization-navigation.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(organizationNavigationScript)
	})
	mux.HandleFunc("GET /frame-order.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(frameOrderScript)
	})
	mux.HandleFunc("GET /performance.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(performanceScript)
	})
	mux.HandleFunc("GET "+organizationLogListPath, p.organizationLogListAPI)
	mux.HandleFunc("GET "+organizationLogStatsPath, p.organizationLogStatsAPI)
	mux.HandleFunc("GET "+organizationLogResourcesPath, p.organizationLogResourcesAPI)
	mux.Handle("PUT "+projectIssueBulkStatusPath, crossOrigin.Handler(http.HandlerFunc(p.projectIssueBulkStatusAPI)))
	mux.HandleFunc("GET /api/0/organizations/{organization}/issues/{issue}/tags/{$}", shared.issueTagsAPI)
	mux.HandleFunc("GET /api/0/organizations/{organization}/releases/{version}/{$}", shared.releaseAPI)
	mux.HandleFunc("GET /api/0/projects/{organization}/{project}/releases/{version}/{$}", shared.releaseAPI)
	mux.HandleFunc("PUT /api/0/organizations/{organization}/releases/{version}/{$}", shared.releaseAPI)
	mux.HandleFunc("PUT /api/0/projects/{organization}/{project}/releases/{version}/{$}", shared.releaseAPI)
	mux.HandleFunc("DELETE /api/0/organizations/{organization}/releases/{version}/{$}", shared.deleteReleaseAPI)
	mux.HandleFunc("DELETE /api/0/projects/{organization}/{project}/releases/{version}/{$}", shared.deleteReleaseAPI)
	mux.HandleFunc("POST /api/0/organizations/{organization}/releases/{$}", shared.registerReleaseAPI)
	mux.HandleFunc("POST /api/0/projects/{organization}/{project}/releases/{$}", shared.registerReleaseAPI)
	catalog := func(w http.ResponseWriter, r *http.Request) {
		shared.releaseCatalogAPI(w, r, p.publicURL)
	}
	mux.HandleFunc("GET /api/0/organizations/{organization}/releases/{$}", catalog)
	mux.HandleFunc("GET /api/0/projects/{organization}/{project}/releases/{$}", catalog)
	artifacts := func(w http.ResponseWriter, r *http.Request) {
		shared.releaseArtifactCatalogAPI(w, r, p.publicURL)
	}
	for _, files := range []string{
		"/api/0/organizations/{organization}/releases/{version}/files/",
		"/api/0/projects/{organization}/{project}/releases/{version}/files/",
	} {
		mux.HandleFunc("GET "+files+"{$}", artifacts)
		mux.HandleFunc("GET "+files+"{artifact}/{$}", artifacts)
		mux.HandleFunc("DELETE "+files+"{artifact}/{$}", shared.removeReleaseArtifactAPI)
		mux.HandleFunc("POST "+files+"{$}", func(w http.ResponseWriter, r *http.Request) {
			setAPIHeaders(w)
			w.Header().Set("Allow", "GET")
			writeAPIError(w, http.StatusMethodNotAllowed, "Use the artifact bundle upload endpoint.")
		})
	}
	deployPath := "/api/0/organizations/{organization}/releases/{version}/deploys"
	for _, path := range []string{deployPath, deployPath + "/{$}"} {
		mux.HandleFunc("GET "+path, shared.releaseDeploymentAPI)
		mux.HandleFunc("POST "+path, shared.releaseDeploymentAPI)
	}
	commitPath := "/api/0/organizations/{organization}/releases/{version}/commits"
	for _, path := range []string{commitPath, commitPath + "/{$}"} {
		mux.HandleFunc("GET "+path, shared.releaseCommitAPI)
		mux.HandleFunc("POST "+path, shared.releaseCommitAPI)
	}
	mux.Handle("POST /organizations/{organization}/projects/new", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.createOrganizationProject), true)))
	if shared.operatorEmail != "" {
		p.projectManager = shared
		p.projectEditor = shared
		operator.HandleFunc("GET /projects/{project}/delete", p.projectDeletePage)
		operator.HandleFunc("POST /projects/{project}/delete", p.projectDeletePage)
		operator.HandleFunc("POST /projects/{project}/issues/{issue}/assignment/person", shared.assignIssuePerson)
	}
	if p.projectManager != nil {
		operator.HandleFunc("POST /projects", p.addProject)
	}
	operator.HandleFunc("GET /projects/{project}/settings", p.projectSettings)
	mux.Handle("POST /projects/{project}/settings", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.projectSettings), true)))
	mux.Handle("POST /projects/{project}/keys", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.addProjectKey), true)))
	mux.Handle("POST /projects/{project}/keys/{key}/revoke", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.revokeProjectKey), true)))
	operator.HandleFunc("GET /projects/{project}/teams", p.projectTeamsPage)
	operator.HandleFunc("GET /projects/{project}/teams/{team}/unlink", p.unlinkProjectTeamPage)
	mux.Handle("POST /projects/{project}/teams", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.projectTeamsPage), true)))
	mux.Handle("POST /projects/{project}/teams/{team}/unlink", crossOrigin.Handler(p.authenticate(http.HandlerFunc(p.unlinkProjectTeamPage), true)))
	if p.projectEditor != nil {
		operator.HandleFunc("POST /projects/{project}/environments/{environment}", p.setEnvironmentHidden)
		operator.HandleFunc("POST /projects/{project}/issues/{issue}/status", p.setIssueStatus)
		operator.HandleFunc("POST /projects/{project}/issues/{issue}/resolve-in-release", p.resolveIssueInRelease)
		operator.HandleFunc("POST /projects/{project}/issues/{issue}/resolve-in-next-release", p.resolveIssueInNextRelease)
		operator.HandleFunc("POST /projects/{project}/issues/{issue}/assignment", p.setIssueTeam)
		operator.HandleFunc("POST /projects/{project}/issues/{issue}/comments", p.addIssueComment)
		operator.HandleFunc("POST /projects/{project}/issues/{issue}/comments/{comment}/edit", p.editIssueComment)
		operator.HandleFunc("POST /projects/{project}/issues/{issue}/comments/{comment}/delete", p.deleteIssueComment)
		operator.HandleFunc("POST /projects/{project}/releases", p.createRelease)
		operator.HandleFunc("POST /projects/{project}/releases/metadata", p.editRelease)
		operator.HandleFunc("POST /projects/{project}/releases/deploys", p.createDeployment)
		operator.HandleFunc("POST /projects/{project}/releases/commits", p.setReleaseCommits)
		operator.HandleFunc("POST /projects/{project}/repositories", p.createRepository)
	}
	operator.HandleFunc("GET /{$}", p.listProjects)
	operator.HandleFunc("GET /issues/lookup", p.lookupShortID)
	operator.HandleFunc("GET /projects/{project}", p.showProject)
	operator.HandleFunc("GET /projects/{project}/environments", p.showEnvironments)
	operator.HandleFunc("GET /projects/{project}/releases", p.showReleases)
	operator.HandleFunc("GET /projects/{project}/repositories", p.showRepositories)
	operator.HandleFunc("GET /projects/{project}/issues/{issue}", p.showIssue)
	operator.HandleFunc("GET /projects/{project}/alerts", p.showProjectAlerts)
	operator.HandleFunc("GET "+projectAlertWebhookPortalPath, p.projectAlertWebhookPortal)
	mux.HandleFunc("GET /project-alert-webhook.js", serveProjectAlertWebhookScript)
	for _, path := range []string{projectAlertCreatePortalPath, projectAlertEditPortalPath} {
		operator.HandleFunc("GET "+path, p.projectAlertFormPortal)
		mux.Handle("POST "+path, crossOrigin.Handler(
			p.authenticate(http.HandlerFunc(p.projectAlertFormPortal), true)))
	}
	mux.Handle("POST "+projectAlertDeletePortalPath, crossOrigin.Handler(
		p.authenticate(http.HandlerFunc(p.projectAlertDeletePortal), true)))
	operator.HandleFunc("GET /projects/{project}/issues/{issue}/user-reports", p.showIssueUserReports)
	operator.HandleFunc("GET /projects/{project}/issues/{issue}/events/{event}", p.showEvent)

	mux.HandleFunc("GET /healthz", p.health)
	mux.HandleFunc("GET /app.css", p.appStylesheet)
	mux.HandleFunc("POST /api/{project}/envelope/{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Expose-Headers", "Retry-After, X-Sentry-Rate-Limits")
		p.ingest(w, r, envelopeTransport)
	})
	mux.HandleFunc("OPTIONS /api/{project}/envelope/{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Sentry-Auth, Sentry-Trace, Baggage")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/{project}/store/{$}", func(w http.ResponseWriter, r *http.Request) {
		p.ingest(w, r, legacyStoreTransport)
	})
	mux.HandleFunc("POST /api/{project}/security/{$}", p.captureCSP)
	mux.HandleFunc("GET "+feedbackWidgetPath+"{$}", p.embedFeedback)
	mux.HandleFunc("POST "+feedbackWidgetPath+"{$}", p.embedFeedback)
	mux.HandleFunc("GET /login", p.showLogin)
	mux.Handle("POST /accounts/oidc/cancel", crossOrigin.Handler(http.HandlerFunc(p.cancelOIDC)))
	mux.Handle("POST "+oidcRedirectPath, crossOrigin.Handler(http.HandlerFunc(p.beginOrganizationOIDC)))
	mux.HandleFunc("GET /api/settings/{$}", p.organizationLoginSettings)
	mux.Handle("POST /login/oidc", crossOrigin.Handler(http.HandlerFunc(p.beginOrganizationOIDC)))
	mux.Handle("POST /login/{loginOrg}/oidc", crossOrigin.Handler(http.HandlerFunc(p.beginOrganizationOIDC)))
	mux.HandleFunc("GET /accounts/oidc/{provider}/login/callback/{$}", p.finishOrganizationOIDC)
	mux.HandleFunc("GET /api/settings/{loginOrg}/{$}", p.organizationLoginSettings)
	loginPages := http.NewServeMux()
	loginPages.Handle("GET "+oidcFinalizePath, http.RedirectHandler("/", http.StatusFound))
	loginPages.HandleFunc("GET "+totpSignInPath, p.showTOTPSignIn)
	loginPages.HandleFunc("GET /login/{loginOrg}", p.showLogin)
	mux.Handle("POST /login", crossOrigin.Handler(http.HandlerFunc(p.signIn)))
	mux.Handle("POST /logout", crossOrigin.Handler(http.HandlerFunc(p.signOut)))
	mux.Handle("/", crossOrigin.Handler(p.authenticate(operator, false)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", portalContentSecurityPolicy)
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if _, pattern := loginPages.Handler(r); pattern != "" {
				loginPages.ServeHTTP(w, r)
				return
			}
			// Organization pages overlap the untyped project and invitation patterns.
			if _, pattern := organizationPages.Handler(r); pattern != "" {
				organizationPages.ServeHTTP(w, r)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (p *portal) authenticate(next http.Handler, allowAccountWrite bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token := sessionToken(r)
		session, present := p.sessions.get(token, time.Now())
		if present && session.accountID != 0 {
			active, err := p.sharedAccounts.browserAccountCurrent(r.Context(), session.browserIdentity)
			if err == nil && !active {
				if updated, ok := p.sessions.refreshAfterTOTPChange(r.Context(), token, session.browserIdentity); ok {
					session = updated
					active, err = p.sharedAccounts.browserAccountCurrent(r.Context(), session.browserIdentity)
				}
			}
			if err != nil {
				readError(w, r, "read account", err)
				return
			}
			if !active {
				p.sessions.discardStaleAccountSession(token, session.browserIdentity)
				present = false
			} else if !allowAccountWrite && r.Method != http.MethodGet && r.Method != http.MethodHead {
				http.Error(w, "This account has read access", http.StatusForbidden)
				return
			}
		}
		if !present {
			if user, password, provided := r.BasicAuth(); provided && p.operatorCredentials(user, password) {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="GoodSentry", charset="UTF-8"`)
			http.Error(w, "Authentication required", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), browserSessionKey{}, session)))
	})
}

func (p *portal) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := p.db.Ping(ctx); err != nil {
		http.Error(w, "PostgreSQL unavailable", http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (p *portal) listProjects(w http.ResponseWriter, r *http.Request) {
	organizations, err := p.issueOrganizations(r.Context())
	if err != nil {
		readError(w, r, "list issue organizations", err)
		return
	}
	sharedAccount := currentAccountID(r.Context()) > 0
	var selected *issueOrganization
	if query := r.URL.Query(); sharedAccount && query.Has("organization") {
		slug := query.Get("organization")
		index := slices.IndexFunc(organizations, func(organization issueOrganization) bool {
			return organization.Slug == slug
		})
		if index < 0 {
			http.NotFound(w, r)
			return
		}
		selected = &organizations[index]
	}

	var projects []project
	if selected != nil {
		projects, err = p.sharedAccounts.projectsForOrganization(r.Context(), &selected.Slug)
	} else {
		projects, err = p.projects(r.Context())
	}
	if err != nil {
		readError(w, r, "list projects", err)
		return
	}
	var teams []projectTeam
	if selected != nil {
		session, _ := currentBrowserSession(r.Context())
		teams, err = p.organizationProjectTeams(r.Context(), session, selected.Slug)
	} else if p.projectManager != nil && !sharedAccount {
		teams, err = p.projectManager.projectTeams(r.Context())
	}
	if err != nil {
		readError(w, r, "list teams", err)
		return
	}
	session, signedIn := currentBrowserSession(r.Context())
	canCreate := p.allowOrgCreate || len(organizations) == 0
	if sharedAccount && !canCreate {
		canCreate, err = p.canShowOrganizationForm(r.Context(), session)
		if err != nil {
			readError(w, r, "read organization creation availability", err)
			return
		}
	}
	var navigationIntegrity string
	if sharedAccount && len(organizations) > 0 {
		navigationIntegrity = setPortalScriptPolicy(w, organizationNavigationScript)
	}
	render(w, "projects", struct {
		NavigationIntegrity   string
		Projects              []project
		Teams                 []projectTeam
		Organizations         []issueOrganization
		ActiveOrganization    *issueOrganization
		SignedIn              bool
		SharedAccount         bool
		CanCreateOrganization bool
	}{navigationIntegrity, projects, teams, organizations, selected, signedIn, sharedAccount, canCreate})
}

func (p *portal) addProject(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid project form", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.PostForm.Get("name"))
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 80 || strings.ContainsRune(name, 0) {
		http.Error(w, "Project name must contain 1 to 80 characters", http.StatusBadRequest)
		return
	}
	slug := strings.ToLower(strings.TrimSpace(r.PostForm.Get("slug")))
	if slug == "" {
		slug = newProjectSlug(name)
	}
	if !projectSlugPattern.MatchString(slug) {
		http.Error(w, "Use up to 50 lowercase letters, digits, hyphens or underscores for the slug", http.StatusBadRequest)
		return
	}
	platform := strings.TrimSpace(r.PostForm.Get("platform"))
	if utf8.RuneCountInString(platform) > 64 || strings.ContainsRune(platform, 0) {
		http.Error(w, "Platform must contain at most 64 characters", http.StatusBadRequest)
		return
	}
	teamID := positiveID(r.PostForm.Get("team_id"))
	if r.PostForm.Has("team_id") && teamID == 0 {
		http.Error(w, "Select a team", http.StatusBadRequest)
		return
	}
	id, err := p.projectManager.createProject(r.Context(), projectInput{
		TeamID: teamID, Name: name, Slug: slug, Platform: platform,
	})
	if err != nil {
		var databaseError *pgconn.PgError
		switch {
		case errors.Is(err, errSelectTeam), errors.Is(err, errSharedProjectName):
			http.Error(w, err.Error(), http.StatusBadRequest)
		case errors.As(err, &databaseError) && databaseError.Code == "23505":
			http.Error(w, "A project with that slug already exists", http.StatusConflict)
		default:
			readError(w, r, "create project", err)
		}
		return
	}
	http.Redirect(w, r, "/projects/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// The page treats the search box as plain text and tags as exact values.
// Only offer a bulk change if the API will interpret both filters identically.
func issueResultsQuery(text string, tag issueTagFilter) (string, bool) {
	raw := text
	if tag.Key != "" {
		raw = tag.Key + `:"` + tag.Value + `"`
		if text != "" {
			raw += " " + text
		}
	}
	parsed, ok := parseIssueListQuery(raw)
	if !ok || parsed.text != text || parsed.level != nil || parsed.status != nil || len(parsed.hasTags) != 0 {
		return "", false
	}
	if tag.Key != "" && (len(parsed.tagKeys) != 1 || parsed.tagKeys[0] != tag.Key || parsed.tagValues[0] != tag.Value) {
		return "", false
	}
	return raw, true
}

func (p *portal) showProject(w http.ResponseWriter, r *http.Request) {
	projectID := positiveID(r.PathValue("project"))
	selectedProject, err := p.project(r.Context(), projectID)
	if err != nil {
		readError(w, r, "read project", err)
		return
	}
	filters := r.URL.Query()
	environment := filters.Get("environment")
	if utf8.RuneCountInString(environment) > 255 || strings.ContainsRune(environment, 0) {
		http.Error(w, "Invalid environment name", http.StatusBadRequest)
		return
	}
	statusCode := filters.Get("status")
	var selectedStatus *issueStatus
	if statusCode != "" {
		value, valid := parseIssueStatus(statusCode)
		if !valid {
			http.Error(w, "Invalid issue status filter", http.StatusBadRequest)
			return
		}
		selectedStatus = &value
	}
	sort, valid := parseIssueSort(filters.Get("sort"))
	if !valid {
		http.Error(w, "Invalid issue sort", http.StatusBadRequest)
		return
	}
	query := strings.TrimSpace(filters.Get("query"))
	if !utf8.ValidString(query) || utf8.RuneCountInString(query) > 1000 || strings.ContainsRune(query, 0) {
		http.Error(w, "Invalid issue search", http.StatusBadRequest)
		return
	}
	tag, valid := parseIssueTagFilter(r.URL.Path, filters)
	if !valid {
		http.Error(w, "Invalid issue tag filter", http.StatusBadRequest)
		return
	}
	issues, err := p.issues(r.Context(), projectID, issueListOptions{
		environment: environment, status: selectedStatus, sort: sort, query: query,
		tagKey: tag.Key, tagValue: tag.Value,
	})
	if err != nil {
		readError(w, r, "list issues", err)
		return
	}
	for index := range issues {
		issues[index].ShortID = displayShortID(selectedProject, issues[index].ShortNumber)
	}
	keys, err := p.projectKeys(r.Context(), projectID)
	if err != nil {
		readError(w, r, "list project keys", err)
		return
	}
	keyViews := make([]projectKeyView, 0, len(keys))
	for _, key := range keys {
		keyViews = append(keyViews, p.projectKeyView(projectID, key))
	}
	environments, err := p.projectEnvironments(r.Context(), projectID, environmentsVisible)
	if err != nil {
		readError(w, r, "list project environments", err)
		return
	}
	otherEnvironment := environment
	for _, option := range environments {
		if option.Name == environment {
			otherEnvironment = ""
			break
		}
	}
	canManageSettings, err := p.sharedAccounts.canManageProjectSettings(r.Context(), projectID)
	if err != nil {
		readError(w, r, "check project settings permissions", err)
		return
	}
	var issueActionsIntegrity, bulkStatusEndpoint, mergeEndpoint string
	if currentAccountID(r.Context()) > 0 && selectedProject.OrganizationID != 0 && len(issues) != 0 {
		organization := strconv.FormatInt(selectedProject.OrganizationID, 10)
		bulkStatusEndpoint = "/api/0/projects/" + organization + "/" + url.PathEscape(selectedProject.Slug) + "/issues/"
		issueActionsIntegrity = setPortalScriptPolicy(w, organizationIssueMergeScript)
		w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; connect-src 'self'")
		if len(issues) > 1 {
			mergeEndpoint = "/api/0/organizations/" + organization + "/issues/"
		}
	}
	resultsQuery, canUpdate := issueResultsQuery(query, tag)
	render(w, "project", struct {
		Project               project
		Keys                  []projectKeyView
		CanManageSettings     bool
		Issues                []issue
		Environments          []projectEnvironment
		Environment           string
		OtherEnvironment      string
		Status                string
		StatusOptions         []issueStatus
		Sort                  string
		SortOptions           []issueSort
		Query                 string
		Tag                   issueTagFilter
		BulkStatusEndpoint    string
		MergeEndpoint         string
		IssueActionsIntegrity string
		SelectionLimit        int
		ResultsQuery          string
		CanUpdateResults      bool
	}{selectedProject, keyViews, canManageSettings, issues, environments, environment, otherEnvironment, statusCode, issueStatusOptions[:], sort.Code, issueSortOptions[:], query, tag, bulkStatusEndpoint, mergeEndpoint, issueActionsIntegrity, projectStatusSelectionLimit, resultsQuery, canUpdate})
}

func (p *portal) showIssue(w http.ResponseWriter, r *http.Request) {
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	selectedProject, err := p.project(r.Context(), projectID)
	if err != nil {
		readError(w, r, "read project", err)
		return
	}
	selectedIssue, err := p.issue(r.Context(), projectID, issueID)
	if err != nil {
		readError(w, r, "read issue", err)
		return
	}
	events, err := p.events(r.Context(), projectID, issueID)
	if err != nil {
		readError(w, r, "list occurrences", err)
		return
	}
	if len(events) == 0 && p.logArchive != nil {
		archived, err := p.archivedOccurrence(r.Context(), selectedProject, issueID, "")
		switch {
		case err == nil:
			events = append(events, archived)
		case !errors.Is(err, pgx.ErrNoRows):
			readError(w, r, "find latest archived occurrence", err)
			return
		}
	}
	reports, err := p.userReports(r.Context(), projectID, issueID)
	if err != nil {
		readError(w, r, "read feedback", err)
		return
	}
	var editable bool
	if p.projectEditor != nil && currentAccountID(r.Context()) == 0 {
		editable, err = p.projectEditor.hasProjectOperatorMembership(r.Context(), projectID)
		if err != nil {
			readError(w, r, "check issue permissions", err)
			return
		}
	}
	tags, err := p.issueTags(r.Context(), projectID, issueID)
	if err != nil {
		readError(w, r, "read issue tags", err)
		return
	}
	comments, err := p.issueComments(r.Context(), projectID, issueID, editable)
	if err != nil {
		readError(w, r, "read issue comments", err)
		return
	}
	assignment, err := p.issueAssignment(r.Context(), projectID, issueID, editable)
	if err != nil {
		readError(w, r, "read issue assignment", err)
		return
	}
	var resolutionReleases []projectRelease
	if editable {
		resolutionReleases, err = p.projectReleases(r.Context(), projectID, "")
		if err != nil {
			readError(w, r, "list issue resolution releases", err)
			return
		}
	}
	sharedAccount := currentAccountID(r.Context()) != 0
	commentAction := "comments"
	if sharedAccount {
		commentAction = "discussion/comments"
	}
	selectedIssue.ShortID = displayShortID(selectedProject, selectedIssue.ShortNumber)
	integrity := ""
	if len(events) > 0 && len(events[0].causes) > 0 {
		integrity = setPortalScriptPolicy(w, frameOrderScript)
	}
	render(w, "issue", struct {
		FrameIntegrity     string
		Project            project
		Issue              issue
		Events             []event
		Reports            []userReport
		SignedIn           bool
		CanTriage          bool
		CanAddComment      bool
		CommentAction      string
		Assignment         issueAssignment
		ResolutionReleases []projectRelease
		Comments           []issueComment
		Tags               []issueTagGroup
	}{integrity, selectedProject, selectedIssue, events, reports, sharedAccount, editable, editable || (sharedAccount && len(comments) < 50), commentAction, assignment, resolutionReleases, comments, tags})
}

func (p *portal) showEvent(w http.ResponseWriter, r *http.Request) {
	projectID, issueID := positiveID(r.PathValue("project")), positiveID(r.PathValue("issue"))
	id := r.PathValue("event")
	if !validEventID(id) {
		http.NotFound(w, r)
		return
	}
	selectedProject, err := p.project(r.Context(), projectID)
	if err != nil {
		readError(w, r, "read project", err)
		return
	}
	selectedIssue, err := p.issue(r.Context(), projectID, issueID)
	if err != nil {
		readError(w, r, "read issue", err)
		return
	}
	selectedEvent, err := p.event(r.Context(), projectID, issueID, strings.ToLower(id))
	if errors.Is(err, pgx.ErrNoRows) && p.logArchive != nil {
		selectedEvent, err = p.archivedOccurrence(r.Context(), selectedProject, issueID, id)
	}
	if err != nil {
		readError(w, r, "read occurrence", err)
		return
	}
	// The request details already show structural release and environment.
	if selectedEvent.Environment != "" {
		delete(selectedEvent.Tags, "environment")
	}
	if selectedEvent.Release != "" {
		delete(selectedEvent.Tags, "release")
	}
	integrity := ""
	if selectedEvent.CSP == nil {
		integrity = setPortalScriptPolicy(w, frameOrderScript)
	}
	render(w, "event", struct {
		FrameIntegrity string
		Project        project
		Issue          issue
		Event          event
	}{integrity, selectedProject, selectedIssue, selectedEvent})
}

type ingestTransport uint8

const (
	envelopeTransport ingestTransport = iota
	legacyStoreTransport
	cspReportTransport
)

func (p project) intakeRetrySeconds() int {
	rate := max(p.OrganizationDropRate, p.IngestDropRate)
	if p.OrganizationIngestPaused || rate >= 100 {
		return 600
	}
	if dropAtRate(p.OrganizationDropRate) || dropAtRate(p.IngestDropRate) {
		return int(math.Ceil(0.02 * math.Pow(float64(rate), 2.3)))
	}
	return 0
}

func dropAtRate(rate int) bool {
	return rate > 0 && rand.IntN(101) <= rate
}

func writeIngestThrottle(w http.ResponseWriter, transport ingestTransport, retrySeconds int) {
	contentType, body := "text/html; charset=utf-8", "Too Many Requests"
	if transport != envelopeTransport {
		contentType, body = "application/json", `{"message": "Please retry later"}`
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Retry-After", strconv.Itoa(retrySeconds))
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(body))
}

func (p *portal) ingest(w http.ResponseWriter, r *http.Request, transport ingestTransport) {
	unauthorized := http.StatusForbidden
	invalidPayload := http.StatusBadRequest
	if transport == legacyStoreTransport {
		unauthorized = http.StatusUnauthorized
		invalidPayload = http.StatusUnprocessableEntity
	}
	projectID := positiveID(r.PathValue("project"))
	key := ingestKey(r)
	if projectID == 0 || key == "" {
		http.Error(w, "Invalid project key", unauthorized)
		return
	}
	selectedProject, err := p.authenticateProject(r.Context(), projectID, key)
	if errors.Is(err, pgx.ErrNoRows) {
		http.Error(w, "Invalid project key", unauthorized)
		return
	}
	if err != nil {
		readError(w, r, "authenticate envelope", err)
		return
	}
	if retrySeconds := selectedProject.intakeRetrySeconds(); retrySeconds != 0 {
		writeIngestThrottle(w, transport, retrySeconds)
		return
	}
	payload, err := p.ingestLimits.readIngestPayload(w, r, transport)
	var captured envelopeCapture
	if err == nil {
		if transport == legacyStoreTransport {
			captured.Event, err = parseEvent(payload, legacyStoreTransport)
		} else {
			captured, err = parseEnvelope(payload)
		}
	}
	switch {
	case errors.Is(err, errContentEncoding):
		http.Error(w, err.Error(), http.StatusUnsupportedMediaType)
	case errors.Is(err, errEnvelopeTooBig),
		transport == envelopeTransport && errors.Is(err, errDecodedPayloadTooBig):
		http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
	case errors.Is(err, errDecodedPayloadTooBig), errors.Is(err, errDeflateBody), errors.Is(err, errBrotliBody), errors.Is(err, errZstdBody):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case err != nil:
		http.Error(w, err.Error(), invalidPayload)
	case captured.Transaction == nil && captured.Event.ID == "" && len(captured.Reports) == 0:
		if p.sharedAccounts != nil && len(captured.Logs) != 0 {
			saved, err := p.sharedAccounts.saveStructuredLogEnvelope(r.Context(), projectID, captured.Logs)
			if err != nil {
				readError(w, r, "save structured logs", err)
				return
			}
			if saved {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":null}`))
				return
			}
		}
		if captured.SpanBatch {
			// Standalone spans do not create transaction groups.
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte("{}"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		if captured.Transaction != nil && p.sharedAccounts != nil {
			if err := p.sharedAccounts.saveTransaction(r.Context(), projectID, captured.Transaction, p.logArchive != nil); err != nil {
				readError(w, r, "save transaction", err)
				return
			}
			captured.ID = captured.Transaction.ID
		}
		occurrence := captured.Event
		var issueID int64
		if occurrence.ID != "" {
			occurrence.clientAddress = p.loginTransport.ingestClientAddress(r)
			issueID, err = p.saveEvent(r.Context(), projectID, occurrence)
			if err != nil {
				readError(w, r, "save occurrence", err)
				return
			}
		}
		for _, report := range captured.Reports {
			if err := p.saveUserReport(r.Context(), projectID, report); err != nil {
				readError(w, r, "save feedback", err)
				return
			}
		}
		if (occurrence.ID != "" || captured.Transaction != nil) && p.sharedAccounts != nil && !p.otlpLogs.Disabled && len(captured.Logs) > 0 {
			if _, err := p.sharedAccounts.saveStructuredLogEnvelope(r.Context(), projectID, captured.Logs); err != nil {
				readError(w, r, "save structured logs from event envelope", err)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if transport == legacyStoreTransport {
			if issueID == 0 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				w.Write([]byte(`{"detail":[{"message":"Duplicate event id"}]}`))
				return
			}
			w.Write([]byte(`{"event_id":"` + occurrence.ID + `"}`))
			return
		}
		if occurrence.ID != "" {
			captured.ID = occurrence.ID
		}
		if captured.ID == "" {
			w.Write([]byte(`{"id":null}`))
			return
		}
		// Validation restricts the event ID to hexadecimal characters.
		w.Write([]byte(`{"id":"` + captured.ID + `"}`))
	}
}

func positiveID(raw string) int64 {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

func portalScriptIntegrity(body []byte) string {
	digest := sha256.Sum256(body)
	return "sha256-" + base64.StdEncoding.EncodeToString(digest[:])
}

func setPortalScriptPolicy(w http.ResponseWriter, body []byte, additional ...string) string {
	integrity := portalScriptIntegrity(body)
	policy := portalContentSecurityPolicy + "; script-src '" + integrity + "'"
	for _, hash := range additional {
		if hash != "" {
			policy += " '" + hash + "'"
		}
	}
	w.Header().Set("Content-Security-Policy", policy)
	return integrity
}

func render(w http.ResponseWriter, name string, data any) {
	renderStatus(w, http.StatusOK, name, data)
}

func renderStatus(w http.ResponseWriter, status int, name string, data any) {
	var body bytes.Buffer
	if err := views.ExecuteTemplate(&body, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, "Portal unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	body.WriteTo(w)
}

func readError(w http.ResponseWriter, r *http.Request, operation string, err error) {
	if errors.Is(err, pgx.ErrNoRows) {
		http.NotFound(w, r)
		return
	}
	var databaseError *pgconn.PgError
	if errors.As(err, &databaseError) {
		log.Printf("%s failed (PostgreSQL SQLSTATE %s)", operation, databaseError.Code)
	} else {
		log.Printf("%s failed", operation)
	}
	http.Error(w, "PostgreSQL operation failed", http.StatusInternalServerError)
}
