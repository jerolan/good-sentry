package portal

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgtype"
)

var issueListAccessSQL = organizationAPICredentialSQL + `,
organization_visible AS (
	SELECT DISTINCT organization.id
	FROM credential c
	JOIN organizations_ext_organizationuser member ON member.user_id = c.user_id
	JOIN organizations_ext_organization organization ON organization.id = member.organization_id
	WHERE c.allowed AND member.role IN (0, 1, 2, 3) AND NOT organization.is_deleted
		AND (($5::int <> 0 AND organization.id = $5) OR ($5 = 0 AND $6 <> '' AND organization.slug = $6))
), visible_project AS (
	SELECT project.id, project.organization_id
	FROM organization_visible organization
	JOIN projects_project project ON project.organization_id = organization.id
	WHERE NOT project.is_deleted AND ($7::text IS NULL OR project.slug = $7)
		AND ($26::bigint[] IS NULL OR project.id = ANY($26::bigint[]))
), matching_event_issues AS NOT MATERIALIZED (
	SELECT event.issue_id
	FROM visible_project project
	JOIN issue_events_issueevent event ON event.organization_id = project.organization_id
	WHERE ($18::boolean AND event.id = $17::uuid) OR (NOT $18 AND event.event_id = $17)
), short_issue AS (
	SELECT issue.id
	FROM visible_project project
	JOIN issue_events_issue issue ON issue.project_id = project.id AND NOT issue.is_deleted
	WHERE issue.short_id = $19::integer
	ORDER BY issue.id
	LIMIT 1
), visible_issues AS NOT MATERIALIZED (
	SELECT issue.id, project.id AS project_id, project.organization_id, observed.last_seen, issue.first_seen, observed.count AS occurrence_count,
		(LOG(10, GREATEST(observed.count, 1)) + EXTRACT(EPOCH FROM observed.last_seen) / 300000.0)
			::double precision AS issue_priority
	FROM visible_project project
	JOIN issue_events_issue issue ON issue.project_id = project.id AND NOT issue.is_deleted
	JOIN issue_events_issueindex observed ON observed.issue_id = issue.id AND observed.organization_id = project.organization_id
	WHERE COALESCE(
		issue.id = (SELECT id FROM short_issue),
		($15::bigint[] IS NULL OR issue.id = ANY($15::bigint[]))
		AND ($13::smallint IS NULL OR observed.status = $13)
		AND ($20::smallint IS NULL OR observed.level = $20)
		AND ($24::timestamptz IS NULL OR issue.first_seen >= $24)
		AND ($25::timestamptz IS NULL OR issue.first_seen <= $25)
		AND ($21::text IS NULL OR EXISTS (
			SELECT 1
			FROM issue_events_issuetag tag
			JOIN issue_events_tagkey tag_key ON tag_key.id = tag.tag_key_id
			WHERE tag.issue_id = issue.id AND tag.organization_id = project.organization_id
				AND tag_key.key = $21
		))
		AND ($17::uuid IS NULL OR issue.id IN (SELECT issue_id FROM matching_event_issues))
		AND ($22::text IS NULL OR EXISTS (
			SELECT 1
			FROM issue_events_issuetag tag
			JOIN issue_events_tagkey tag_key ON tag_key.id = tag.tag_key_id
			JOIN issue_events_tagvalue tag_value ON tag_value.id = tag.tag_value_id
			WHERE tag.issue_id = issue.id AND tag.organization_id = project.organization_id
				AND tag_key.key = $22 AND tag_value.value = $23::text
		))
		AND ($16::text = '' OR observed.fts_document @@ plainto_tsquery('english', $16)
			OR (strpos($16, '*') > 0 AND issue.title ILIKE '%' || replace($16, '*', '%') || '%'))
		AND (COALESCE(cardinality($14::text[]), 0) = 0 OR EXISTS (
			SELECT 1
			FROM issue_events_issuetag tag
			JOIN issue_events_tagkey tag_key ON tag_key.id = tag.tag_key_id
			JOIN issue_events_tagvalue tag_value ON tag_value.id = tag.tag_value_id
			WHERE tag.issue_id = issue.id AND tag.organization_id = project.organization_id
				AND tag_key.key = 'environment' AND tag_value.value = ANY($14::text[])
		))
	)
)
`

func projectIssueTimeOrder(code string) (column string, descending bool, valid bool) {
	switch code {
	case "-last_seen":
		return "last_seen", true, true
	case "last_seen":
		return "last_seen", false, true
	case "-first_seen":
		return "first_seen", true, true
	case "first_seen":
		return "first_seen", false, true
	default:
		return "last_seen", true, false
	}
}

func issueListSQL(column string, descending, reverse bool) string {
	order, seek := "ASC", ">"
	if descending != reverse {
		order, seek = "DESC", "<"
	}
	positionType := "timestamptz"
	switch column {
	case "occurrence_count":
		positionType = "bigint"
	case "issue_priority":
		positionType = "double precision"
	}
	return issueListAccessSQL + fmt.Sprintf(`,
page AS (
	SELECT id, project_id, organization_id, %[4]s AS position
	FROM visible_issues
	WHERE $8::%[5]s IS NULL OR %[4]s %[2]s $8
		OR ($10::bigint > 0 AND %[4]s = $8 AND id %[2]s $10)
	ORDER BY position %[1]s, id %[1]s
	OFFSET $11 LIMIT $12
), documents AS (
	SELECT scope.id, scope.position, jsonb_build_object(
		'slug', project.slug,
		'shortId', COALESCE(issue.short_id, -1),
		'issue', jsonb_build_object(`+issueRecordDocumentFieldsSQL+`)
	) AS document FROM page scope`+issueRecordDocumentJoinsSQL+`
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM organization_visible), EXISTS (SELECT 1 FROM short_issue),
	(SELECT count(*) FROM (SELECT id FROM visible_issues LIMIT %[3]d) counted),
	COALESCE(
		(SELECT jsonb_agg(jsonb_build_object('id', id, 'position', position, 'document', document)
			ORDER BY position %[1]s, id %[1]s) FROM documents),
		'[]'::jsonb
	)
`, order, seek, catalogMaxHits, column, positionType)
}

type projectIssueQuery struct {
	status   *issueStatus
	level    *int16
	hasTag   *string
	tagKey   *string
	tagValue string
	text     string
}

func parseProjectIssueQuery(raw string) (projectIssueQuery, bool) {
	var query projectIssueQuery
	if _, valid := catalogText(raw); !valid {
		return query, false
	}
	remaining := strings.TrimSpace(raw)
	for remaining != "" {
		field, next := remaining, ""
		if boundary := strings.IndexFunc(remaining, unicode.IsSpace); boundary >= 0 {
			field, next = remaining[:boundary], remaining[boundary:]
		}
		key, value, structured := strings.Cut(field, ":")
		if !structured {
			break
		}
		if key == "" || strings.ContainsAny(key, "\"'\\") {
			return projectIssueQuery{}, false
		}
		if value != "" && (value[0] == '"' || value[0] == '\'') {
			rawValue := remaining[len(key)+1:]
			closing := strings.IndexByte(rawValue[1:], rawValue[0])
			if closing < 0 {
				return projectIssueQuery{}, false
			}
			value, next = rawValue[1:closing+1], rawValue[closing+2:]
			if next != "" && strings.IndexFunc(next, unicode.IsSpace) != 0 {
				return projectIssueQuery{}, false
			}
		} else if strings.ContainsAny(value, "\"'\\") {
			return projectIssueQuery{}, false
		}
		switch key {
		case "is":
			status, known := parseIssueStatus(value)
			if !known || query.status != nil {
				return projectIssueQuery{}, false
			}
			query.status = &status
		case "level":
			if query.level != nil {
				return projectIssueQuery{}, false
			}
			level := int16(-1) // An unknown reference severity has no matching issue.
			switch value {
			case "sample", "debug", "info", "warning", "error", "fatal":
				level = glitchTipV7Level(value)
			}
			query.level = &level
		case "has":
			if query.hasTag != nil {
				return projectIssueQuery{}, false
			}
			query.hasTag = &value
		default:
			if query.tagKey != nil {
				return projectIssueQuery{}, false
			}
			query.tagKey, query.tagValue = &key, value
		}
		remaining = strings.TrimSpace(next)
	}
	if remaining == "" {
		return query, true
	}
	query.text = strings.Join(strings.Fields(remaining), " ")
	if strings.ContainsAny(query.text, "\"'\\") {
		return projectIssueQuery{}, false
	}
	if _, directID := parseUUIDCatalogPosition(query.text); directID {
		return projectIssueQuery{}, false
	}
	return query, true
}

func projectIssueEventID(query string) pgtype.UUID {
	var id pgtype.UUID
	if id.Scan(query) != nil || (len(query) == 36 && !strings.EqualFold(query, id.String())) {
		return pgtype.UUID{}
	}
	return id
}

var projectIssueLookbackPattern = regexp.MustCompile(`^now *- *([0-9]+) *([mhd]) *$`)

func parseProjectIssueDateBound(parameters url.Values, name string, now time.Time) (*time.Time, bool) {
	if !parameters.Has(name) {
		return nil, true
	}
	value := parameters.Get(name)
	if value == "now" {
		return &now, true
	}
	if parts := projectIssueLookbackPattern.FindStringSubmatch(value); parts != nil {
		unit := time.Minute
		switch parts[2] {
		case "h":
			unit = time.Hour
		case "d":
			unit = 24 * time.Hour
		}
		amount, err := strconv.ParseInt(parts[1], 10, 64)
		if err != nil || amount > math.MaxInt64/int64(unit) {
			return nil, false
		}
		bound := now.Add(-time.Duration(amount) * unit)
		return &bound, true
	}
	bound, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return nil, false
	}
	return &bound, true
}

func validIssueEnvironmentFilters(environments []string) bool {
	for _, environment := range environments {
		if _, valid := catalogText(environment); !valid {
			return false
		}
	}
	return true
}

func (p *portal) projectIssueListAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	parameters, parameterErr := url.ParseQuery(r.URL.RawQuery)
	ids, validIDs := parseProjectIssueIDs(parameters["id"])
	now := time.Now()
	start, validStart := parseProjectIssueDateBound(parameters, "start", now)
	end, validEnd := parseProjectIssueDateBound(parameters, "end", now)
	valid := validIDs && validStart && validEnd && parameterErr == nil
	query := parameters.Get("query")
	projectSlug := r.PathValue("project")
	var shortNumber *int32
	if parameters.Get("shortIdLookup") == "1" {
		if shortProject, number := parseGlitchTipIssueShortID(query); shortProject == projectSlug {
			shortNumber = number
		}
	}
	eventID := projectIssueEventID(query)
	serverEventID := eventID.Bytes[6]>>4 == 7 && eventID.Bytes[8]&0xc0 == 0x80
	var issueQuery projectIssueQuery
	if !eventID.Valid {
		var validQuery bool
		issueQuery, validQuery = parseProjectIssueQuery(query)
		valid = valid && validQuery
	}
	environments := parameters["environment"]
	valid = valid && validIssueEnvironmentFilters(environments)
	for key := range parameters {
		switch key {
		case "limit", "cursor", "sort", "query", "environment", "id", "shortIdLookup", "start", "end":
		default:
			valid = false
		}
	}
	order := "-last_seen"
	if parameters.Has("sort") {
		order = parameters.Get("sort")
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	input := issueListRequest{
		credentials: []any{session.accountID, session.passwordVersion[:], token, glitchTipEventScopes, orgID, orgSlug},
		project:     &projectSlug, query: issueQuery, environments: environments, ids: ids,
		eventID: eventID, serverEventID: serverEventID, shortNumber: shortNumber, start: start, end: end,
		valid: valid,
	}
	if order == "priority" || order == "-priority" {
		input.column, input.descending = "issue_priority", order == "-priority"
		limit, cursor, validCursor := readCatalogQuery(parameters, parseProjectIssuePriority, parseProjectIssuePriority)
		input.valid = input.valid && validCursor
		serveIssueListPage(p, w, r, input, limit, cursor, formatProjectIssuePriority)
		return
	}
	if order == "count" || order == "-count" {
		input.column, input.descending = "occurrence_count", order == "-count"
		limit, cursor, validCursor := readCatalogQuery(parameters, parseProjectIssueCount, parseProjectIssueCount)
		input.valid = input.valid && validCursor
		serveIssueListPage(p, w, r, input, limit, cursor, formatProjectIssueCount)
		return
	}
	column, descending, validOrder := projectIssueTimeOrder(order)
	input.column, input.descending = column, descending
	limit, cursor, validCursor := catalogQuery(parameters)
	input.valid = input.valid && validOrder && validCursor
	serveIssueListPage(p, w, r, input, limit, cursor, formatCatalogTime)
}

type issueListRequest struct {
	credentials   []any
	project       *string
	projectIDs    []int64
	query         projectIssueQuery
	environments  []string
	ids           []int64
	eventID       pgtype.UUID
	serverEventID bool
	shortNumber   *int32
	start         *time.Time
	end           *time.Time
	column        string
	descending    bool
	valid         bool
}

func parseProjectIssueCount(value string) (int64, bool) {
	count, err := strconv.ParseInt(value, 10, 64)
	return count, err == nil && count >= 0
}

func formatProjectIssueCount(count int64) string {
	return strconv.FormatInt(count, 10)
}

func parseProjectIssuePriority(value string) (float64, bool) {
	priority, err := strconv.ParseFloat(value, 64)
	return priority, err == nil && !math.IsNaN(priority) && !math.IsInf(priority, 0)
}

func formatProjectIssuePriority(priority float64) string {
	return strconv.FormatFloat(priority, 'g', -1, 64)
}

func serveIssueListPage[T catalogValue](p *portal, w http.ResponseWriter, r *http.Request,
	input issueListRequest, limit int, cursor catalogCursor[T], format func(T) string,
) {
	position, offset := cursor.Position, cursor.Offset
	if cursor.Keyset.Position != nil {
		position, offset = cursor.Keyset.Position, 0
	}
	arguments := append(input.credentials, input.project, position, strings.TrimRight(p.publicURL.String(), "/"),
		cursor.Keyset.ID, offset, limit+1)
	arguments = append(arguments, input.query.status, input.environments, input.ids, input.query.text,
		input.eventID, input.serverEventID, input.shortNumber, input.query.level, input.query.hasTag,
		input.query.tagKey, input.query.tagValue, input.start, input.end, input.projectIDs)
	var authenticated, scoped, visible, shortHit bool
	var hits int
	var items []catalogItem[T]
	err := p.db.QueryRow(r.Context(), issueListSQL(input.column, input.descending, cursor.Reverse), arguments...).
		Scan(&authenticated, &scoped, &visible, &shortHit, &hits, &items)
	switch {
	case err != nil:
		readError(w, r, "read issues", err)
		return
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	case !input.valid:
		message := "Provide valid issue IDs, cursor, limit, first-seen bounds, time, count or priority sort, text, status, severity or tag query, or environment filter."
		if input.project == nil {
			message = "Provide valid project IDs, environments, a cursor, a limit or latest-first sort."
		}
		writeGlitchTipAPIError(w, http.StatusUnprocessableEntity, message)
		return
	case !scoped:
		writeGlitchTipAPIError(w, http.StatusForbidden, projectEventScopeError)
		return
	case !visible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Organization not found.")
		return
	}

	page, previous, next := catalogPage(items, limit, cursor)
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
	if input.eventID.Valid {
		matchingEventID, _ := json.Marshal(hex.EncodeToString(input.eventID.Bytes[:]))
		for _, document := range documents {
			document["matchingEventId"] = matchingEventID
		}
	}
	if shortHit || input.eventID.Valid {
		w.Header().Set("X-Sentry-Direct-Hit", "1")
	}
	writeCatalogHeaders(w, r, p.publicURL, hits, previous, next, format)
	_ = json.NewEncoder(w).Encode(documents)
}
