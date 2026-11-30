package portal

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"unicode/utf8"
)

// The pinned v7 API accepts any of event:read, event:write, and event:admin.
const glitchTipEventScopes = (1 << 7) | (1 << 8) | (1 << 9)

func (s *glitchTipV7Store) issueTagsAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	token := glitchTipAPIToken(r)
	if token == "" {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	organization := r.PathValue("organization")
	if !utf8.ValidString(organization) {
		organization = ""
	}
	orgID, orgSlug := glitchTipAPIOrganization(organization)
	issueID := positiveID(r.PathValue("issue"))
	key := r.URL.Query().Get("key")
	validKey := utf8.ValidString(key) && !strings.ContainsRune(key, 0)
	if !validKey {
		key = ""
	}

	var authenticated, allowed bool
	var document json.RawMessage
	err := s.db.QueryRow(r.Context(), glitchTipIssueTagsAPIRead, token,
		glitchTipEventScopes, orgID, orgSlug, issueID, key, validKey).Scan(&authenticated, &allowed, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "issue tags API database operation failed")
		writeGlitchTipAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "The API token requires event:read, event:write, or event:admin.")
	case len(document) == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case !validKey:
		writeGlitchTipAPIError(w, http.StatusBadRequest, "Invalid tag key")
	default:
		_, _ = w.Write(document)
	}
}

const glitchTipIssueTagsAPIRead = glitchTipAPICredential + `
, visible_issue AS (
	SELECT i.id, p.organization_id
	FROM issue_events_issue i
	JOIN projects_project p ON p.id = i.project_id
	JOIN organizations_ext_organization o ON o.id = p.organization_id
	JOIN issue_events_issueindex x ON x.issue_id = i.id AND x.organization_id = o.id
	WHERE i.id = $5 AND NOT i.is_deleted AND NOT p.is_deleted AND NOT o.is_deleted
		AND (($3 <> 0 AND o.id = $3) OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
		AND EXISTS (
			SELECT 1 FROM credential c
			JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
			WHERE c.allowed AND m.organization_id = o.id AND m.role IN (0, 1, 2, 3)
		)
), value_counts AS (
	SELECT k.key, v.value, sum(t.count) AS count
	FROM visible_issue i
	JOIN issue_events_issuetag t ON t.issue_id = i.id AND t.organization_id = i.organization_id
	JOIN issue_events_tagkey k ON k.id = t.tag_key_id
	JOIN issue_events_tagvalue v ON v.id = t.tag_value_id
	WHERE $7::boolean AND ($6 = '' OR k.key = $6)
	GROUP BY k.key, v.value
	ORDER BY count DESC, k.key, v.value
	LIMIT 100000
), key_totals AS (
	SELECT key, count(*) AS unique_values, sum(count) AS total_values,
		jsonb_agg(jsonb_build_object('key', key, 'name', value, 'value', value, 'count', count)
			ORDER BY count DESC, value) AS top_values
	FROM value_counts GROUP BY key
)
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	CASE WHEN EXISTS (SELECT 1 FROM visible_issue) THEN COALESCE((
		SELECT jsonb_agg(jsonb_build_object(
			'key', key, 'name', key, 'uniqueValues', unique_values,
			'totalValues', total_values, 'topValues', top_values
		) ORDER BY key) FROM key_totals
	), '[]'::jsonb) END
`
