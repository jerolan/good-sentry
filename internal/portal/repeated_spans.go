package portal

import (
	"context"
	"errors"
	"io/fs"
	"math"
	"sort"
	"time"
)

type repeatedSpan struct {
	Name         string  `json:"transactionName"`
	Op           string  `json:"op"`
	Description  string  `json:"description"`
	Count        int     `json:"totalSpans"`
	Transactions int     `json:"transactionCount"`
	Ratio        float64 `json:"spansPerTxn"`
	Average      float64 `json:"avgDuration"`
	Total        float64 `json:"totalTime"`
}

func (archive *logArchive) repeatedSpans(ctx context.Context, org int64, start, end time.Time, q spanGroupQuery, threshold float64) ([]repeatedSpan, error) {
	result := []repeatedSpan{}
	if archive == nil || org == 0 || !start.Before(end) || q.limit == 0 {
		return result, nil
	}
	type key struct{ name, op, description string }
	type stats struct {
		ids   map[string]struct{}
		count int
		total float64
	}
	groups := make(map[key]*stats)
	err := archive.read(ctx, func(reader archiveReader) error {
		return reader.visitSpans(org, start, end, func(row archivedSpan) error {
			if !q.matches(row) {
				return nil
			}
			k := key{row.Name, row.Op, row.Description}
			g := groups[k]
			if g == nil {
				g = &stats{ids: make(map[string]struct{})}
				groups[k] = g
			}
			g.ids[row.TransactionID] = struct{}{}
			g.total += row.Duration
			g.count++
			return nil
		})
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for k, g := range groups {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		ratio := float64(g.count) / float64(len(g.ids))
		if ratio <= threshold {
			continue
		}
		result = append(result, repeatedSpan{Name: k.name, Op: k.op, Description: k.description, Count: g.count, Transactions: len(g.ids), Ratio: math.Round(ratio*10) / 10, Average: g.total / float64(g.count), Total: g.total})
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Ratio != b.Ratio {
			return a.Ratio > b.Ratio
		}
		if a.Name != b.Name {
			return a.Name < b.Name
		}
		if a.Op != b.Op {
			return a.Op < b.Op
		}
		return a.Description < b.Description
	})
	return result[:min(len(result), q.limit)], nil
}
