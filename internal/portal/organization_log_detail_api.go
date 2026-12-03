package portal

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

const organizationLogDetailPath = "/api/0/organizations/{organization}/logs/{log}/{$}"

const organizationLogScopeSQL = organizationCatalogAccessSQL + `,
scope AS (
	SELECT id FROM visible_organizations
	WHERE ($5::int <> 0 AND id = $5) OR ($5 = 0 AND $6 <> '' AND slug = $6)
)
`

const organizationLogFieldsSQL = `log.id, log.trace_id, log.span_id, log.severity_number,
	COALESCE(log.level, 0), COALESCE(log.body, ''), COALESCE(log.service, ''),
	COALESCE(log.environment, ''), COALESCE(log.host, ''), COALESCE(log.data, '{}'::jsonb),
	COALESCE(log.project_id, 0)`

const organizationLogDetailSQL = organizationLogScopeSQL + `
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	COALESCE((SELECT id FROM scope), 0), ` + organizationLogFieldsSQL + `
FROM (SELECT 1) AS selected
LEFT JOIN LATERAL (
	SELECT entry.id, entry.trace_id, entry.span_id, entry.severity_number, entry.level,
		entry.body, entry.service, entry.environment, entry.host, entry.data, entry.project_id
	FROM logs_logevent entry
	JOIN scope ON scope.id = entry.organization_id
	WHERE entry.id = $7::uuid
	LIMIT 1
) log ON true
`

type organizationLogDocument struct {
	ID             pgtype.UUID     `json:"id"`
	Timestamp      string          `json:"timestamp"`
	Level          string          `json:"level"`
	Body           string          `json:"body"`
	Service        string          `json:"service"`
	Environment    string          `json:"environment"`
	Host           string          `json:"host"`
	TraceID        pgtype.UUID     `json:"traceID"`
	SpanID         *string         `json:"spanID"`
	SeverityNumber *int16          `json:"severityNumber"`
	Data           json.RawMessage `json:"data"`
	ProjectID      int64           `json:"projectId"`
}

func (p *portal) organizationLogDetailAPI(w http.ResponseWriter, r *http.Request) {
	setGlitchTipAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var selected pgtype.UUID
	_ = selected.Scan(r.PathValue("log"))
	if selected.Bytes[6]>>4 != 7 {
		selected = pgtype.UUID{}
	}
	orgID, orgSlug := glitchTipAPIOrganization(r.PathValue("organization"))
	var row organizationLogRow
	var authenticated, allowed bool
	var organizationID int64
	destinations := append([]any{&authenticated, &allowed, &organizationID}, row.destinations()...)
	err := p.db.QueryRow(r.Context(), organizationLogDetailSQL, session.accountID, session.passwordVersion[:],
		token, glitchTipEventScopes, orgID, orgSlug, selected).Scan(destinations...)
	switch {
	case err != nil:
		readError(w, r, "read organization log detail", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Forbidden")
	case organizationID == 0:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	default:
		p.writeOrganizationLogDetail(w, r, organizationID, selected, row)
	}
}

func (p *portal) writeOrganizationLogDetail(w http.ResponseWriter, r *http.Request, organizationID int64, id pgtype.UUID, row organizationLogRow) {
	if !row.ID.Valid {
		var err error
		row, err = p.logArchive.detail(r.Context(), organizationID, id)
		if errors.Is(err, errLogArchiveBusy) {
			writeGlitchTipAPIError(w, http.StatusServiceUnavailable, "Log archive is busy")
			return
		}
		if err != nil {
			readError(w, r, "read archived organization log detail", err)
			return
		}
		if !row.ID.Valid {
			writeGlitchTipAPIError(w, http.StatusNotFound, "Log event not found")
			return
		}
	}
	document, err := row.document()
	if err != nil {
		readError(w, r, "decode organization log detail", err)
		return
	}
	_ = json.NewEncoder(w).Encode(document)
}

type organizationLogRow struct {
	organizationLogDocument
	level int16
	span  *int64
}

func (row *organizationLogRow) destinations() []any {
	return []any{&row.ID, &row.TraceID, &row.span, &row.SeverityNumber, &row.level,
		&row.Body, &row.Service, &row.Environment, &row.Host, &row.Data, &row.ProjectID}
}

var structuredLogLevels = [...]string{"trace", "debug", "info", "warn", "error", "fatal"}

func (row organizationLogRow) document() (organizationLogDocument, error) {
	document := row.organizationLogDocument
	if row.level < 0 || int(row.level) >= len(structuredLogLevels) {
		return organizationLogDocument{}, fmt.Errorf("invalid log level %d", row.level)
	}
	document.Level = structuredLogLevels[row.level]
	if row.span != nil {
		formatted := fmt.Sprintf("%016x", uint64(*row.span))
		document.SpanID = &formatted
	}
	millis := int64(binary.BigEndian.Uint64(document.ID.Bytes[:8]) >> 16)
	timestamp := time.UnixMilli(millis).UTC()
	document.Timestamp = timestamp.Format(time.RFC3339)
	if timestamp.Nanosecond() != 0 {
		document.Timestamp = timestamp.Format("2006-01-02T15:04:05.000Z")
	}
	return document, nil
}
