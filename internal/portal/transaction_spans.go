package portal

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/parquet-go/parquet-go"
)

type archivedSpan struct {
	TransactionID  string  `parquet:"transaction_id"`
	ProjectID      int32   `parquet:"project_id"`
	OrganizationID int32   `parquet:"organization_id"`
	Name           string  `parquet:"transaction_name"`
	Op             string  `parquet:"op"`
	Description    string  `parquet:"description"`
	Duration       float64 `parquet:"duration"`
	Timestamp      int64   `parquet:"timestamp,timestamp(microsecond)"`
}

type spanBreakdown struct {
	Op          string  `json:"op"`
	Description string  `json:"description"`
	Count       int     `json:"count"`
	Average     float64 `json:"avgDuration"`
	P95         float64 `json:"p95Duration"`
	Total       float64 `json:"totalTime"`
}

var spanSchema = parquet.SchemaOf(archivedSpan{})

func (p *portal) transactionAnalyticsAPI(w http.ResponseWriter, r *http.Request) {
	setAPIHeaders(w)
	session, token := p.accountAPICredentials(r)
	if token == "" && session.accountID <= 0 {
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
		return
	}
	id, slug := parseOrganizationSelector(r.PathValue("organization"))
	now := time.Now().UTC()
	params := r.URL.Query()
	start, okStart := parseIssueDateBound(params, "start", now)
	end, okEnd := parseIssueDateBound(params, "end", now)
	if start == nil {
		v := now.AddDate(0, 0, -7)
		start = &v
	}
	if end == nil {
		end = &now
	}
	var authenticated, allowed bool
	var org int64
	var name string
	err := p.db.QueryRow(r.Context(), transactionScopeSQL+`
 SELECT EXISTS(SELECT 1 FROM credential), EXISTS(SELECT 1 FROM credential WHERE allowed),
 COALESCE((SELECT organization_id FROM matched),0), COALESCE((SELECT transaction FROM matched),'')`,
		session.accountID, session.passwordVersion[:], token, eventScopes, id, slug, positiveID(r.PathValue("group")), nil, nil, nil, "").Scan(&authenticated, &allowed, &org, &name)
	switch {
	case err != nil:
		readError(w, r, "locate transaction spans", err)
	case !authenticated:
		writeAPIError(w, http.StatusUnauthorized, "Unauthorized")
	case !okStart || !okEnd:
		writeAPIError(w, http.StatusUnprocessableEntity, "Invalid span range.")
	case !allowed:
		writeAPIError(w, http.StatusForbidden, projectEventScopeError)
	default:
		var groups any
		if strings.HasSuffix(r.URL.Path, "/trend/") {
			groups, err = p.logArchive.transactionTrend(r.Context(), org, name, *start, *end)
		} else {
			groups, err = p.logArchive.transactionSpans(r.Context(), org, name, *start, *end)
		}
		if err != nil {
			readError(w, r, "read transaction spans", err)
			return
		}
		_ = json.NewEncoder(w).Encode(groups)
	}
}

func (archive *logArchive) transactionSpans(ctx context.Context, org int64, name string, start, end time.Time) ([]spanBreakdown, error) {
	return archive.spanGroups(ctx, org, start, end, spanGroupQuery{name: &name, order: "-total_time", limit: 50})
}

func (archive *logArchive) spanGroups(ctx context.Context, org int64, start, end time.Time, query spanGroupQuery) ([]spanBreakdown, error) {
	result := []spanBreakdown{}
	if archive == nil || org == 0 || !start.Before(end) {
		return result, nil
	}
	type key struct{ op, description string }
	samples := make(map[key][]float64)
	err := archive.read(ctx, func(reader archiveReader) error {
		return reader.visitSpans(org, start, end, func(row archivedSpan) error {
			if query.matches(row) {
				k := key{row.Op, row.Description}
				samples[k] = append(samples[k], row.Duration)
			}
			return nil
		})
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for k, values := range samples {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var total float64
		for _, ms := range values {
			total += ms
		}
		sort.Float64s(values)
		n := len(values)
		result = append(result, spanBreakdown{k.op, k.description, n, total / float64(n), values[n-1-n/20], total})
	}
	desc := strings.HasPrefix(query.order, "-")
	metric := func(group spanBreakdown) float64 {
		switch strings.TrimPrefix(query.order, "-") {
		case "count":
			return float64(group.Count)
		case "avg_duration":
			return group.Average
		default:
			return group.Total
		}
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if x, y := metric(a), metric(b); x != y {
			if desc {
				return x > y
			}
			return x < y
		}
		if a.Op != b.Op {
			return a.Op < b.Op
		}
		return a.Description < b.Description
	})
	return result[:min(len(result), query.limit)], nil
}

func (reader archiveReader) visitSpans(org int64, start, end time.Time, visit func(archivedSpan) error) error {
	base := filepath.Join("cold_storage", "performance_spans", "org_"+strconv.FormatInt(org, 10))
	from, to := start.UnixMicro(), end.UnixMicro()
	return reader.visitPerformanceDays(base, start, end, func(path string, day time.Time) error {
		accept := func(row archivedSpan) (bool, error) {
			if int64(row.OrganizationID) != org || row.Timestamp < from || row.Timestamp >= to {
				return false, nil
			}
			return false, visit(row)
		}
		// Prefer the daily file if compaction has already published it.
		_, err := readArchiveFile(reader, path+".parquet", spanSchema, accept)
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		entries, err := fs.ReadDir(reader.root.FS(), path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if historicalSpanChunk(entry.Name()) {
				if _, err := readArchiveFile(reader, filepath.Join(path, entry.Name()), spanSchema, accept); err != nil {
					return err
				}
			}
		}
		for h := 0; h < 24; h++ {
			hour := day.Add(time.Duration(h) * time.Hour)
			if !hour.Before(end) || !hour.Add(time.Hour).After(start) {
				continue
			}
			if err := readArchiveDay(reader, filepath.Join(path, hour.Format("15")), spanSchema, accept); err != nil {
				return err
			}
		}
		return nil
	})
}

func (reader archiveReader) visitPerformanceDays(base string, start, end time.Time, visit func(string, time.Time) error) error {
	entries, err := fs.ReadDir(reader.root.FS(), base)
	if err != nil {
		return err
	}
	var previous string
	for _, entry := range entries {
		if err := reader.ctx.Err(); err != nil {
			return err
		}
		name := entry.Name()
		if !entry.IsDir() {
			var ok bool
			name, ok = strings.CutSuffix(name, ".parquet")
			if !ok {
				continue
			}
		}
		day, err := time.Parse("20060102", name)
		if err != nil || name == previous || !day.Before(end) || !day.AddDate(0, 0, 1).After(start) {
			continue
		}
		previous = name
		if err := visit(filepath.Join(base, name), day); err != nil {
			return err
		}
	}
	return nil
}

type spanGroupQuery struct {
	name          *string
	projects      []int64
	prefix, order string
	limit         int
}

func (q spanGroupQuery) matches(row archivedSpan) bool {
	return (q.name == nil || row.Name == *q.name) && strings.HasPrefix(row.Op, q.prefix) && (len(q.projects) == 0 || slices.Contains(q.projects, int64(row.ProjectID)))
}
