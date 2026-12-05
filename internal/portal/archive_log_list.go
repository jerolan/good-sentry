package portal

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
)

type archivedLogListQuery struct {
	organizationID int64
	start          time.Time
	end            time.Time
	pageEnd        time.Time
	position       pgtype.UUID
	projectIDs     []int64
	levels         []int16
	service        string
	environment    string
	host           string
	trace          pgtype.UUID
	body           string
	pageLimit      int
	hitLimit       int
}

func (archive *logArchive) list(ctx context.Context, query archivedLogListQuery) ([]organizationLogDocument, int, error) {
	if archive == nil || !query.start.Before(query.end) || (query.pageLimit <= 0 && query.hitLimit <= 0) {
		return nil, 0, nil
	}
	var documents []organizationLogDocument
	var hits int
	err := archive.read(ctx, func(reader archiveReader) error {
		rows, count, err := reader.list(query)
		documents, hits = rows, count
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	return documents, hits, err
}

func (reader archiveReader) list(query archivedLogListQuery) ([]organizationLogDocument, int, error) {
	end := query.end
	if query.hitLimit == 0 && query.pageEnd.Before(end) {
		end = query.pageEnd
	}
	if !query.start.Before(end) {
		return nil, 0, nil
	}
	organizationPath := archiveOrganizationPath(query.organizationID)
	entries, err := fs.ReadDir(reader.root.FS(), organizationPath)
	if err != nil {
		return nil, 0, err
	}
	var days []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() {
			if !strings.HasSuffix(name, ".parquet") {
				continue
			}
			name = strings.TrimSuffix(name, ".parquet")
		}
		day, err := time.Parse("20060102", name)
		if err == nil && day.Before(end) && day.AddDate(0, 0, 1).After(query.start) {
			days = append(days, name)
		}
	}
	slices.Sort(days)
	days = slices.Compact(days)
	slices.Reverse(days)

	fromID := organizationLogTimeBound(query.start).String()
	countEndID := organizationLogTimeBound(query.end).String()
	pageEndID := organizationLogTimeBound(query.pageEnd).String()
	pageAllowed := query.start.Before(query.pageEnd)
	if query.position.Valid {
		pageEndID = min(pageEndID, query.position.String())
	}
	body := strings.ToLower(query.body)
	trace := query.trace.String()

	var hits int
	rows := make([]archivedParquetLog, 0, query.pageLimit)
	for _, day := range days {
		if hits >= query.hitLimit && (!pageAllowed || len(rows) >= query.pageLimit) {
			break
		}
		err := readArchiveDay(reader, filepath.Join(organizationPath, day), archivedLogSchema, func(row archivedParquetLog) (bool, error) {
			if row.OrganizationID != query.organizationID || row.ID < fromID || row.ID >= countEndID ||
				(len(query.projectIDs) > 0 && !slices.Contains(query.projectIDs, row.ProjectID)) ||
				(len(query.levels) > 0 && !slices.Contains(query.levels, row.Level)) ||
				(query.service != "" && query.service != row.Service) ||
				(query.environment != "" && query.environment != row.Environment) ||
				(query.host != "" && query.host != row.Host) ||
				(query.trace.Valid && (row.TraceID == nil || *row.TraceID != trace)) ||
				(body != "" && !strings.Contains(strings.ToLower(row.Body), body)) {
				return false, nil
			}
			if hits < query.hitLimit {
				hits++
			}
			if pageAllowed && query.pageLimit != 0 && row.ID < pageEndID {
				position := sort.Search(len(rows), func(i int) bool { return rows[i].ID <= row.ID })
				if position < query.pageLimit && (position == len(rows) || rows[position].ID != row.ID) {
					if len(rows) == query.pageLimit {
						rows = rows[:query.pageLimit-1]
					}
					rows = slices.Insert(rows, position, row)
				}
			}
			return false, nil
		})
		if err != nil {
			return nil, 0, err
		}
	}
	documents := make([]organizationLogDocument, 0, len(rows))
	for _, stored := range rows {
		var id pgtype.UUID
		if err := id.Scan(stored.ID); err != nil {
			return nil, 0, err
		}
		row, err := stored.logRow(id)
		if err != nil {
			return nil, 0, err
		}
		document, err := row.document()
		if err != nil {
			return nil, 0, err
		}
		documents = append(documents, document)
	}
	return documents, hits, nil
}

func archiveOrganizationPath(organizationID int64) string {
	return filepath.Join("cold_storage", "logs_logevent", "org_"+strconv.FormatInt(organizationID, 10))
}
