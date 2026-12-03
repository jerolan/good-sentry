package portal

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

const organizationLogDetailPath = "/api/0/organizations/{organization}/logs/{log}/{$}"

const organizationLogDetailSQL = organizationCatalogAccessSQL + `,
scope AS (
	SELECT id FROM visible_organizations
	WHERE ($5::int <> 0 AND id = $5) OR ($5 = 0 AND $6 <> '' AND slug = $6)
)
SELECT EXISTS (SELECT 1 FROM credential), EXISTS (SELECT 1 FROM credential WHERE allowed),
	EXISTS (SELECT 1 FROM scope), log.id, log.trace_id, log.span_id, log.severity_number,
	COALESCE(log.level, 0), COALESCE(log.body, ''), COALESCE(log.service, ''),
	COALESCE(log.environment, ''), COALESCE(log.host, ''), COALESCE(log.data, '{}'::jsonb),
	COALESCE(log.project_id, 0)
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

type organizationLogDetail struct {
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
	var document organizationLogDetail
	var authenticated, allowed, organizationVisible bool
	var level int16
	var span *int64
	err := p.db.QueryRow(r.Context(), organizationLogDetailSQL, session.accountID, session.passwordVersion[:],
		token, glitchTipEventScopes, orgID, orgSlug, selected).Scan(
		&authenticated, &allowed, &organizationVisible, &document.ID, &document.TraceID, &span,
		&document.SeverityNumber, &level, &document.Body, &document.Service, &document.Environment,
		&document.Host, &document.Data, &document.ProjectID,
	)
	switch {
	case err != nil:
		readError(w, r, "read organization log detail", err)
	case !authenticated:
		writeGlitchTipAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !allowed:
		writeGlitchTipAPIError(w, http.StatusForbidden, "Forbidden")
	case !organizationVisible:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Not found.")
	case !document.ID.Valid:
		writeGlitchTipAPIError(w, http.StatusNotFound, "Log event not found")
	default:
		levels := [...]string{"trace", "debug", "info", "warn", "error", "fatal"}
		if level < 0 || int(level) >= len(levels) {
			readError(w, r, "decode organization log detail", fmt.Errorf("invalid log level %d", level))
			return
		}
		document.Level = levels[level]
		if span != nil {
			formatted := fmt.Sprintf("%016x", uint64(*span))
			document.SpanID = &formatted
		}
		millis := int64(binary.BigEndian.Uint64(document.ID.Bytes[:8]) >> 16)
		timestamp := time.UnixMilli(millis).UTC()
		document.Timestamp = timestamp.Format(time.RFC3339)
		if timestamp.Nanosecond() != 0 {
			document.Timestamp = timestamp.Format("2006-01-02T15:04:05.000Z")
		}
		_ = json.NewEncoder(w).Encode(document)
	}
}
