package portal

import (
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Bit 3 of the pinned GlitchTip v7 APIToken.scopes field grants project:releases.
const glitchTipReleaseScope = 1 << 3

func (s *glitchTipV7Store) releaseAPI(w http.ResponseWriter, r *http.Request) {
	setReleaseAPIHeaders(w)
	token := releaseAPIToken(r)
	if token == "" {
		writeReleaseAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}

	orgID, orgSlug := releaseAPIOrganization(r.PathValue("organization"))
	projectSlug, version := r.PathValue("project"), r.PathValue("version")
	if strings.ContainsAny(projectSlug, "/\x00") || strings.ContainsAny(version, "/\x00") || !validReleaseMetadata(version) {
		orgID, orgSlug, projectSlug, version = 0, "", "", ""
	}
	query := glitchTipReleaseAPIRead
	params := []any{token, glitchTipReleaseScope, orgID, orgSlug, projectSlug, version}
	invalid := false
	if r.Method == http.MethodPut {
		update, valid := readReleaseAPIUpdate(w, r)
		invalid = !valid
		query = glitchTipReleaseAPIVisible + glitchTipReleaseAPIUpdate + glitchTipReleaseAPIResponse
		params = append(params, update.Ref, update.ReleasedAt, valid)
	}
	var authenticated, allowed bool
	var document json.RawMessage
	err := s.db.QueryRow(r.Context(), query, params...).Scan(&authenticated, &allowed, &document)
	if err != nil {
		slog.ErrorContext(r.Context(), "release API database operation failed")
		writeReleaseAPIError(w, http.StatusInternalServerError, "Internal server error")
		return
	}
	switch {
	case !authenticated:
		writeReleaseAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case invalid:
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(`{"detail":[{"type":"value_error","loc":["body","payload"],"msg":"Expected an optional source reference and an ISO 8601 date or Unix timestamp."}]}`))
	case !allowed:
		writeReleaseAPIError(w, http.StatusForbidden, "The API token requires project:releases.")
	case len(document) == 0:
		writeReleaseAPIError(w, http.StatusNotFound, "Not found.")
	default:
		_, _ = w.Write(document)
	}
}

const glitchTipReleaseAPICredential = `
WITH credential AS (
	SELECT t.user_id, t.scopes, (t.scopes & $2::bigint) <> 0 AS allowed
	FROM api_tokens_apitoken t JOIN users_user u ON u.id = t.user_id
	WHERE t.token = $1 AND u.is_active
)
`

const glitchTipReleaseAPIReachable = `
	SELECT r.* FROM releases_release r
	JOIN organizations_ext_organization o ON o.id = r.organization_id
	WHERE NOT o.is_deleted
		AND (($3 <> 0 AND o.id = $3) OR ($3 = 0 AND $4 <> '' AND o.slug = $4))
		AND EXISTS (
			SELECT 1 FROM credential c
			JOIN organizations_ext_organizationuser m ON m.user_id = c.user_id
			WHERE c.allowed AND m.organization_id = o.id AND m.role IN (0, 1, 2, 3)
		)
		AND ($5 = '' OR EXISTS (
			SELECT 1 FROM releases_release_projects rp
			JOIN projects_project p ON p.id = rp.project_id AND p.organization_id = o.id
			WHERE rp.release_id = r.id AND p.slug = $5 AND NOT p.is_deleted
		))
`

const glitchTipReleaseAPIVisible = glitchTipReleaseAPICredential + ", visible_release AS (" +
	glitchTipReleaseAPIReachable + "AND r.version = $6)"

const glitchTipReleaseAPIRead = glitchTipReleaseAPIVisible + ", result AS (SELECT * FROM visible_release)" + glitchTipReleaseAPIResponse

const glitchTipReleaseAPIUpdate = `, result AS (
	UPDATE releases_release r SET ref = $7, released = $8
	FROM visible_release visible WHERE r.id = visible.id AND $9::boolean
	RETURNING r.*
)`

const glitchTipReleaseAPIResponse = `
SELECT EXISTS (SELECT 1 FROM credential),
	EXISTS (SELECT 1 FROM credential WHERE allowed),
	(
		SELECT ` + glitchTipReleaseAPIJSON + `
		FROM result r
		LEFT JOIN sourcecode_repository src ON src.id = r.repository_id AND src.organization_id = r.organization_id
	)
`

const glitchTipReleaseAPIJSON = `jsonb_build_object(
	'version', r.version, 'shortVersion', r.version, 'ref', r.ref, 'url', r.url,
	'dateCreated', r.created, 'dateReleased', r.released, 'data', r.data,
	'commitCount', r.commit_count, 'deployCount', r.deploy_count,
	'repository', CASE WHEN src.id IS NOT NULL THEN jsonb_build_object('id', src.id::text, 'name', src.name) END,
	'projects', COALESCE((
		SELECT jsonb_agg(jsonb_build_object('name', p.name, 'slug', p.slug) ORDER BY p.id)
		FROM releases_release_projects rp
		JOIN projects_project p ON p.id = rp.project_id AND p.organization_id = r.organization_id
		WHERE rp.release_id = r.id AND NOT p.is_deleted
	), '[]'::jsonb)
)`

type releaseAPIUpdate struct {
	Ref        *string
	ReleasedAt *time.Time
}

func readReleaseAPIFields(w http.ResponseWriter, r *http.Request, limit int64) map[string]json.RawMessage {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil {
		return nil
	}
	return fields
}

func readReleaseAPIUpdate(w http.ResponseWriter, r *http.Request) (releaseAPIUpdate, bool) {
	return parseReleaseAPIUpdate(readReleaseAPIFields(w, r, 8192))
}

func parseReleaseAPIUpdate(fields map[string]json.RawMessage) (releaseAPIUpdate, bool) {
	if fields == nil {
		return releaseAPIUpdate{}, false
	}
	var update releaseAPIUpdate
	if ref, supplied := fields["ref"]; supplied {
		if json.Unmarshal(ref, &update.Ref) != nil || (update.Ref != nil && !validReleaseMetadata(*update.Ref)) {
			return releaseAPIUpdate{}, false
		}
	}
	date, supplied := fields["dateReleased"]
	switch {
	case !supplied:
		now := time.Now().UTC()
		update.ReleasedAt = &now
	case string(date) != "null":
		value, valid := parseReleaseAPIDate(date)
		if !valid {
			return releaseAPIUpdate{}, false
		}
		update.ReleasedAt = &value
	}
	return update, true
}

func parseReleaseAPIDate(raw json.RawMessage) (time.Time, bool) {
	input := string(raw)
	if input[0] == '"' {
		if json.Unmarshal(raw, &input) != nil {
			return time.Time{}, false
		}
		if len(input) > len(time.DateOnly) && strings.ContainsRune("t _", rune(input[len(time.DateOnly)])) {
			input = input[:len(time.DateOnly)] + "T" + input[len(time.DateOnly)+1:]
		}
		if strings.HasSuffix(input, "z") {
			input = strings.TrimSuffix(input, "z") + "Z"
		}
		input = strings.ReplaceAll(input, "−", "-")
		for _, layout := range []string{
			time.RFC3339Nano, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04Z07:00", "2006-01-02T15:04Z0700",
			"2006-01-02T15:04:05", "2006-01-02T15:04", time.DateOnly,
		} {
			if date, err := time.Parse(layout, input); err == nil {
				date = date.UTC()
				return date, date.Year() >= 1 && date.Year() <= 9999
			}
		}
	}
	epoch, err := strconv.ParseFloat(input, 64)
	if err != nil || math.IsNaN(epoch) || math.IsInf(epoch, 0) {
		return time.Time{}, false
	}
	// The pinned reference interprets values beyond this threshold as Unix milliseconds.
	if math.Abs(epoch) > 20_000_000_000 {
		epoch /= 1_000
	}
	if epoch < -62_135_596_800 || epoch >= 253_402_300_800 {
		return time.Time{}, false
	}
	seconds, fraction := math.Modf(epoch)
	date := time.Unix(int64(seconds), int64(math.Round(fraction*1_000_000))*1_000).UTC()
	return date, date.Year() >= 1 && date.Year() <= 9999
}

func releaseAPIOrganization(segment string) (int, string) {
	if segment == "" || strings.ContainsAny(segment, "/\x00") {
		return 0, ""
	}
	if strings.Trim(segment, "0123456789") != "" {
		return 0, segment
	}
	id, err := strconv.ParseInt(segment, 10, 32)
	if err != nil || id < 1 || segment[0] == '0' {
		return 0, ""
	}
	return int(id), ""
}

func setReleaseAPIHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
}

func releaseAPIToken(r *http.Request) string {
	authorization := strings.Fields(r.Header.Get("Authorization"))
	if len(authorization) != 2 || !strings.EqualFold(authorization[0], "Bearer") || len(authorization[1]) != 64 {
		return ""
	}
	token := authorization[1]
	if _, err := hex.DecodeString(token); err != nil {
		return ""
	}
	return token
}

func writeReleaseAPIError(w http.ResponseWriter, status int, detail string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"detail": detail})
}
