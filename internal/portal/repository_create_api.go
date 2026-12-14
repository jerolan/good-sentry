package portal

import (
	"encoding/json"
	"net/http"
	"unicode/utf8"
)

const repositoryInsertSQL = organizationScopedViewerSQL + `,
inserted AS (
    INSERT INTO sourcecode_repository (organization_id, name, url, provider, status, created)
    SELECT id, $7, $9, $10, 'active', CURRENT_TIMESTAMP FROM organization_scope
    WHERE viewer_allowed AND $11::boolean
    ON CONFLICT (organization_id, name) DO NOTHING
    RETURNING *
)
SELECT EXISTS (SELECT 1 FROM credential),
    EXISTS (SELECT 1 FROM credential WHERE allowed),
    COALESCE((SELECT viewer_role FROM organization_scope), -1),
    EXISTS (SELECT 1 FROM organization_scope WHERE viewer_allowed),
    (SELECT ` + repositoryDocumentSQL + ` FROM inserted r)`

func repositoryInput(fields map[string]json.RawMessage) (repository, bool) {
	var name, url *string
	if json.Unmarshal(fields["name"], &name) != nil || name == nil || !validReleaseMetadata(*name) || utf8.RuneCountInString(*name) > 200 {
		return repository{}, false
	}
	repo := repository{Name: *name, Provider: json.RawMessage("{}")}
	if raw, ok := fields["url"]; ok {
		if json.Unmarshal(raw, &url) != nil || url == nil || !validReleaseMetadata(*url) || utf8.RuneCountInString(*url) > 200 {
			return repository{}, false
		}
		repo.URL = *url
	}
	if raw, ok := fields["provider"]; ok {
		var metadata map[string]json.RawMessage
		if json.Unmarshal(raw, &metadata) != nil {
			return repository{}, false
		}
		if metadata != nil {
			repo.Provider = raw
		}
	}
	return repo, true
}

func (p *portal) createRepositoryAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if (token == "" && session.accountID <= 0) || !p.loginTransportAllowed(r) {
		writeAPIError(w, http.StatusForbidden, "Permission denied.")
		return
	}
	orgID, slug := parseOrganizationSelector(r.PathValue("organization"))
	repo, valid := repositoryInput(readAPIFields(w, r, 64<<10))
	var result scopedOrganizationResult
	err := p.db.QueryRow(r.Context(), repositoryInsertSQL, session.accountID, session.passwordVersion[:], token,
		organizationDetailTokenWriteScopes, orgID, slug, repo.Name, organizationDetailScopeByRole[:],
		repo.URL, repo.Provider, valid).Scan(&result.authenticated, &result.scoped, &result.viewerRole, &result.roleAllowed, &result.document)
	switch {
	case err != nil:
		readError(w, r, "register organization repository", err)
	case !result.authenticated || !result.scoped:
		writeAPIError(w, http.StatusForbidden, "Permission denied.")
	case result.viewerRole < 0:
		writeAPIError(w, http.StatusNotFound, "Organization not found.")
	case !result.roleAllowed:
		writeAPIError(w, http.StatusForbidden, organizationRoleScopeDenial(result.viewerRole, organizationDetailScopeByRole[:], organizationDetailTokenWriteScopes, organizationDetailWriteScopeNames))
	case !valid:
		writeAPIError(w, http.StatusUnprocessableEntity, "Invalid repository metadata.")
	case len(result.document) == 0:
		writeAPIError(w, http.StatusConflict, "A repository with this name already exists.")
	default:
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(result.document)
	}
}
