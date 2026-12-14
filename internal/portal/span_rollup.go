package portal

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/parquet-go/parquet-go"
)

type hourlySpan struct {
	ProjectID    int32   `parquet:"project_id"`
	Transaction  string  `parquet:"transaction_name"`
	Op           string  `parquet:"op"`
	Description  string  `parquet:"description"`
	Count        int64   `parquet:"count"`
	Duration     float64 `parquet:"sum_duration"`
	Minimum      float64 `parquet:"min_duration"`
	Maximum      float64 `parquet:"max_duration"`
	P50          float64 `parquet:"p50"`
	P95          float64 `parquet:"p95"`
	Transactions int64   `parquet:"transaction_count"`
	Hour         int64   `parquet:"hour_bucket,timestamp(microsecond:local)"`
}

type spanGroupKey struct {
	project               int32
	name, op, description string
}

type spanSamples struct {
	durations    []float64
	transactions map[string]struct{}
	total        float64
}

type hourSummary struct {
	groups    map[spanGroupKey]*spanSamples
	remaining int
}

// Budget the data retained for exact percentiles and distinct transactions.
// Repeated descriptions and IDs are charged only on first use. The estimates
// include space for growing slices and maps, not the streamed raw batches.
func newHourSummary() *hourSummary {
	return &hourSummary{groups: make(map[spanGroupKey]*spanSamples), remaining: 80 << 20}
}

func (h *hourSummary) add(row spanFileRow) error {
	key := spanGroupKey{row.ProjectID, row.Transaction, row.Op, row.Description}
	group := h.groups[key]
	cost := 16
	if group == nil {
		cost += 256 + len(key.name) + len(key.op) + len(key.description)
	}
	distinct := true
	if group != nil {
		_, known := group.transactions[row.TransactionID]
		distinct = !known
	}
	if distinct {
		cost += 64 + len(row.TransactionID)
	}
	if cost > h.remaining {
		return errors.New("hourly span statistics exceed local compaction capacity")
	}
	h.remaining -= cost
	if group == nil {
		group = &spanSamples{transactions: make(map[string]struct{})}
		h.groups[key] = group
	}
	if distinct {
		group.transactions[row.TransactionID] = struct{}{}
	}
	group.total += row.Duration
	group.durations = append(group.durations, row.Duration)
	return nil
}

func (h *hourSummary) rows(hour time.Time) []hourlySpan {
	groups := h.groups
	result := make([]hourlySpan, 0, len(groups))
	for k, g := range groups {
		values := g.durations
		sort.Float64s(values)
		n := len(values)
		result = append(result, hourlySpan{
			ProjectID: k.project, Transaction: k.name, Op: k.op, Description: k.description,
			Count: int64(n), Duration: g.total, Minimum: values[0], Maximum: values[n-1],
			P50: values[(n-1)/2], P95: values[n-1-n/20], Transactions: int64(len(g.transactions)), Hour: hour.UnixMicro(),
		})
	}
	return result
}

// The server calls this between publication batches, so a chunk cannot be
// added by the same writer while its hour is being sealed.
func compactSpanHours(ctx context.Context, directory string, now time.Time) error {
	archive := logArchive{root: directory, slots: make(chan struct{}, 1)}
	return archive.read(ctx, func(reader archiveReader) error {
		base := filepath.Join("cold_storage", "performance_spans")
		orgs, err := fs.ReadDir(reader.root.FS(), base)
		if err != nil {
			return err
		}
		var first error
		for _, entry := range orgs {
			raw, ok := strings.CutPrefix(entry.Name(), "org_")
			id, err := strconv.ParseInt(raw, 10, 32)
			if !entry.IsDir() || !ok || err != nil || id <= 0 {
				continue
			}
			org := filepath.Join(base, entry.Name())
			err = reader.visitPerformanceDays(org, time.Time{}, now, func(dayPath string, day time.Time) error {
				summaryDir := filepath.Join("cold_storage", "performance_spans_rollup", entry.Name(), day.Format("20060102"))
				rawDone, err := reader.dayExists(dayPath)
				if err != nil {
					return err
				}
				summaryDone, err := reader.dayExists(summaryDir)
				if err != nil || rawDone && summaryDone {
					return err
				}
				files, err := fs.ReadDir(reader.root.FS(), dayPath)
				if err != nil {
					return err
				}
				var hours []time.Time
				var failed error
				seen := make(map[string]bool)
				for _, file := range files {
					if err := reader.ctx.Err(); err != nil {
						return err
					}
					h := file.Name()
					if !file.IsDir() {
						var sealed bool
						h, sealed = strings.CutSuffix(h, ".parquet")
						if !sealed {
							continue
						}
					}
					clock, err := time.Parse("15", h)
					if err != nil || len(h) != 2 || seen[h] {
						continue
					}
					seen[h] = true
					hour := day.Add(time.Duration(clock.Hour()) * time.Hour)
					if !now.After(hour.Add(80 * time.Minute)) {
						continue
					}
					hours = append(hours, hour)
					if rawDone || summaryDone {
						continue
					}
					err = reader.compactHour(int32(id), hour, filepath.Join(dayPath, h), summaryDir)
					if err != nil {
						failed = err
					}
				}
				if failed != nil || (len(hours) == 0 && rawDone) || !now.After(day.Add(24*time.Hour+20*time.Minute)) {
					return failed
				}
				return reader.compactDay(int32(id), day, hours, dayPath, summaryDir, rawDone, summaryDone)
			})
			if err != nil && first == nil {
				first = err
			}
		}
		return first
	})
}

var spanFileSchema = parquet.SchemaOf(spanFileRow{})

func (reader archiveReader) compactHour(org int32, hour time.Time, path, summaryDir string) error {
	root := reader.root
	summary := filepath.Join(summaryDir, hour.Format("15")+".parquet")
	if _, err := root.Lstat(summary); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Keep original inputs intact. A missing summary can be regenerated
	// from the same chunks without replacing an already sealed raw hour.
	var batch spanBatch[spanFileRow]
	if _, err := root.Lstat(path + ".parquet"); errors.Is(err, os.ErrNotExist) {
		batch.archive, err = stageArchive[spanFileRow](root, filepath.Dir(path), path+".parquet")
		if err != nil {
			return err
		}
		defer batch.archive.discard()
	} else if err != nil {
		return err
	}
	totals := newHourSummary()
	err := readArchiveDay(reader, path, spanFileSchema, func(row spanFileRow) (bool, error) {
		if row.OrganizationID != org || !time.UnixMicro(row.Timestamp).UTC().Truncate(time.Hour).Equal(hour) {
			return false, errors.New("unexpected span scope in hourly file")
		}
		if err := totals.add(row); err != nil {
			return false, err
		}
		return false, batch.add(row, row.textBytes())
	})
	if err != nil || batch.count == 0 {
		return err
	}
	rows := totals.rows(hour)
	if err := reader.ctx.Err(); err != nil {
		return err
	}
	if err := batch.publish(); err != nil {
		return err
	}
	if err := root.MkdirAll(summaryDir, 0755); err != nil {
		return err
	}
	return writeSpanFile(root, summaryDir, summary, rows)
}
