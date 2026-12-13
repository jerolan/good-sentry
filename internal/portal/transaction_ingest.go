package portal

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type taskTransaction struct {
	ID       string    `json:"event_id"`
	Name     string    `json:"transaction"`
	Start    time.Time `json:"start_timestamp"`
	End      time.Time `json:"timestamp"`
	Contexts struct{ Trace struct{ Status string } }
	Spans    []struct {
		ID              string    `json:"span_id"`
		Start           time.Time `json:"start_timestamp"`
		End             time.Time `json:"timestamp"`
		Op, Description string
	}
}

func parseTask(content []byte, headerID string) (*taskTransaction, error) {
	// Other SDK operations can use a different timestamp format.
	var item struct {
		Contexts struct{ Trace struct{ Op string } }
	}
	if json.Unmarshal(content, &item) != nil || item.Contexts.Trace.Op != "task" {
		return nil, nil
	}
	var task taskTransaction
	if json.Unmarshal(content, &task) != nil {
		return nil, errInvalidEnvelope
	}
	task.ID = strings.ToLower(task.ID)
	if !validEventID(task.ID) || (headerID != "" && !strings.EqualFold(headerID, task.ID)) || task.Name == "" || task.Start.IsZero() || task.End.Before(task.Start) {
		return nil, errInvalidEnvelope
	}
	return &task, nil
}

// The stored distribution has 50 logarithmic intervals from 1 ms to 60 s.
// Outlying values contribute to the closest interval.
func durationBin(ms float64) int {
	if ms <= 1 {
		return 0
	}
	return min(49, int(50*math.Log(ms)/math.Log(60000)))
}

func durationQuantile(bins []int32, percentile int64) float64 {
	var total int64
	for _, n := range bins {
		total += int64(n)
	}
	rank := (total*percentile + 99) / 100
	for i, n := range bins {
		rank -= int64(n)
		if rank <= 0 {
			return (math.Pow(60000, float64(i)/50) + math.Pow(60000, float64(i+1)/50)) / 2
		}
	}
	return 0
}

func (s *postgresStore) saveTask(ctx context.Context, projectID int64, task *taskTransaction, archive bool) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var org int64
		var config json.RawMessage
		// Serialize first inserts as well as updates to each project's distributions.
		err := tx.QueryRow(ctx, `SELECT p.organization_id,p.scrub_config FROM projects_project p
 JOIN organizations_ext_organization o ON o.id=p.organization_id
 WHERE p.id=$1 AND NOT p.is_deleted AND NOT o.is_deleted FOR NO KEY UPDATE OF p`, projectID).Scan(&org, &config)
		if err != nil {
			return err
		}
		policy := s.scrubPolicy
		if len(config) > 0 && string(config) != "null" {
			policy, err = ParseEventScrubPolicy(string(config))
			if err != nil {
				return err
			}
		}
		clean := func(field, value string, limit int) string {
			return truncateText(policy.scrubStringField(field, strings.ReplaceAll(value, "\x00", "")), limit)
		}
		name := clean("transaction", task.Name, 1024)
		var count, failed int64
		var mean float64
		var bins []int32
		err = tx.QueryRow(ctx, `SELECT count,error_count,avg_duration,duration_histogram
 FROM performance_transactiongroup WHERE organization_id=$1 AND project_id=$2
 AND transaction=$3 AND op='task' AND method='' FOR UPDATE`, org, projectID, name).Scan(&count, &failed, &mean, &bins)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if len(bins) == 0 {
			bins = make([]int32, 50)
		}
		if len(bins) != 50 {
			return errors.New("unexpected transaction histogram length")
		}
		ms := float64(task.End.Sub(task.Start)) / float64(time.Millisecond)
		bins[durationBin(ms)]++
		count++
		mean += (ms - mean) / float64(count)
		switch task.Contexts.Trace.Status {
		case "internal_error", "unavailable", "deadline_exceeded", "unimplemented", "permission_denied", "unauthenticated", "resource_exhausted", "data_loss", "aborted", "failed_precondition", "out_of_range", "unknown":
			failed++
		}
		_, err = tx.Exec(ctx, `INSERT INTO performance_transactiongroup
 (organization_id,project_id,transaction,op,method,first_seen,last_seen,count,error_count,avg_duration,duration_histogram,p50,p95)
 VALUES ($1,$2,$3,'task','',now(),now(),$4,$5,$6,$7,$8,$9)
 ON CONFLICT (transaction,project_id,op,method,organization_id) DO UPDATE SET
 last_seen=GREATEST(performance_transactiongroup.last_seen,excluded.last_seen),
 count=excluded.count,error_count=excluded.error_count,avg_duration=excluded.avg_duration,
 duration_histogram=excluded.duration_histogram,p50=excluded.p50,p95=excluded.p95`,
			org, projectID, name, count, failed, mean, bins, durationQuantile(bins, 50), durationQuantile(bins, 95))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO projects_transactioneventprojecthourlystatistic
 (organization_id,project_id,date,count) VALUES ($1,$2,date_trunc('hour',now(),'UTC'),1)
 ON CONFLICT (project_id,organization_id,date) DO UPDATE SET count=projects_transactioneventprojecthourlystatistic.count+1`, org, projectID)
		if err != nil || !archive {
			return err
		}
		var batch pgx.Batch
		for _, span := range task.Spans {
			if len(span.ID) != 16 || span.Start.IsZero() || span.End.Before(span.Start) {
				continue
			}
			if _, err := hex.DecodeString(span.ID); err != nil {
				continue
			}
			batch.Queue(`INSERT INTO performance_spanstaging
 (id,organization_id,project_id,duration,timestamp,transaction_name,span_id,transaction_id,op,description)
 VALUES (uuidv7(),$1,$2,$3,$4,$5,$6,$7,$8,$9)`, org, projectID, float64(span.End.Sub(span.Start))/float64(time.Millisecond),
				span.Start, name, span.ID, task.ID, clean("op", span.Op, 255), clean("description", span.Description, 500))
		}
		if batch.Len() == 0 {
			return nil
		}
		return tx.SendBatch(ctx, &batch).Close()
	})
}
