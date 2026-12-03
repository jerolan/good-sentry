package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

var projectIssueListAccessSQL = projectEventAccessSQL + `,
organization_visible AS (
	SELECT 1
	FROM credential c
	JOIN organizations_ext_organizationuser member ON member.user_id = c.user_id
	JOIN organizations_ext_organization organization ON organization.id = member.organization_id
	WHERE c.allowed AND member.role IN (0, 1, 2, 3) AND NOT organization.is_deleted
		AND (($5::int <> 0 AND organization.id = $5) OR ($5 = 0 AND $6 <> '' AND organization.slug = $6))
), visible_issues AS NOT MATERIALIZED (
	SELECT issue.id, project.id AS project_id, project.organization_id, observed.last_seen
	FROM visible_project project
	JOIN issue_events_issue issue ON issue.project_id = project.id AND NOT issue.is_deleted
	JOIN issue_events_issueindex observed ON observed.issue_id = issue.id AND observed.organization_id = project.organization_id
	WHERE ($13::smallint IS NULL OR observed.status = $13)
		AND (COALESCE(cardinality($14::text[]), 0) = 0 OR EXISTS (
			SELECT 1
			FROM issue_events_issuetag tag
			JOIN issue_events_tagkey tag_key ON tag_key.id = tag.tag_key_id
			JOIN issue_events_tagvalue tag_value ON tag_value.id = tag.tag_value_id
			WHERE tag.issue_id = issue.id AND tag.organization_id = project.organization_id
				AND tag_key.key = 'environment' AND tag_value.value = ANY($14::text[])
		))
)
`

func projectIssueListSQL(reverse bool) string {
	order, seek := "DESC", "<"
	if reverse {
		order, seek = "ASC", ">"
	}
	return projectIssueListAccessSQL + fmt.Sprintf(`,
page AS (
	SELECT * FROM visible_issues
	WHERE $8::timestamptz IS NULL OR last_seen %[2]s $8
		OR ($10::bigint > 0 AND last_seen = $8 AND id %[2]s $10)
	ORDER BY last_seen %[1]s, id %[1]s
	OFFSET $11 LIMIT $12
), documents AS (
	SELECT scope.id, scope.last_seen, jsonb_build_object(
		'slug', project.slug,
		'shortId', COALESCE(issue.short_id, -1),
		'issue', jsonb_build_object(`+issueRecordDocumentFieldsSQL+`)
	) AS document FROM page scope`+issueRecordDocumentJoinsSQL+`
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM organization_visible),
	(SELECT count(*) FROM (SELECT id FROM visible_issues LIMIT %[3]d) counted),
	COALESCE(
		(SELECT jsonb_agg(jsonb_build_object('id', id, 'position', last_seen, 'document', document)
			ORDER BY last_seen %[1]s, id %[1]s) FROM documents),
		'[]'::jsonb
	)
`, order, seek, catalogMaxHits)
}

func projectIssueStatusQuery(raw string) (*issueStatus, bool) {
	query := strings.TrimSpace(raw)
	if query == "" {
		return nil, true
	}
	value, present := strings.CutPrefix(query, "is:")
	if !present {
		return nil, false
	}
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		value = value[1 : len(value)-1]
	}
	status, valid := parseIssueStatus(value)
	return &status, valid
}

func (p *portal) projectIssueListAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	parameters := r.URL.Query()
	limit, cursor, valid := catalogQuery(parameters)
	status, statusValid := projectIssueStatusQuery(parameters.Get("query"))
	valid = valid && statusValid
	environments := parameters["environment"]
	for _, environment := range environments {
		_, validEnvironment := catalogText(environment)
		valid = valid && validEnvironment
	}
	for key := range parameters {
		if key != "limit" && key != "cursor" && key != "sort" && key != "query" && key != "environment" {
			valid = false
		}
	}
	if parameters.Has("sort") && parameters.Get("sort") != "-last_seen" {
		valid = false
	}
	position, offset := cursor.Position, cursor.Offset
	if cursor.Keyset.Position != nil {
		position, offset = cursor.Keyset.Position, 0
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	var authenticated, scoped, visible bool
	var hits int
	var items []datedCatalogItem
	err := p.db.QueryRow(r.Context(), projectIssueListSQL(cursor.Reverse),
		session.accountID, session.passwordVersion[:], token, glitchTipEventScopes, orgID, orgSlug,
		r.PathValue("project"), position, strings.TrimRight(p.publicURL.String(), "/"), cursor.Keyset.ID, offset, limit+1, status, environments,
	).Scan(&authenticated, &scoped, &visible, &hits, &items)
	switch {
	case err != nil:
		readError(w, r, "read project issues", err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !valid:
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, "Provide a valid cursor, limit, single status query, or environment filter.")
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, projectEventScopeError)
		return
	case !visible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
		return
	}

	page, previous, next := datedCatalogPage(items, limit, cursor)
	documents := make([]map[string]json.RawMessage, 0, len(page))
	for _, item := range page {
		var record struct {
			Slug    string          `json:"slug"`
			ShortID int64           `json:"shortId"`
			Issue   json.RawMessage `json:"issue"`
		}
		if err := json.Unmarshal(item.Document, &record); err != nil {
			readError(w, r, "decode project issue page", err)
			return
		}
		document, err := decodeIssueRecordDocument(record.Issue, record.Slug, record.ShortID)
		if err != nil {
			readError(w, r, "decode project issue", err)
			return
		}
		documents = append(documents, document)
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, formatCatalogTime)
	_ = json.NewEncoder(w).Encode(documents)
}
