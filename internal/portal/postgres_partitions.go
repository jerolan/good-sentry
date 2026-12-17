package portal

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const sharedPartitionLock int64 = 628803782938928137
const logPartitionCatalogSQL = `
SELECT pg_get_expr(range_table.relpartbound, range_table.oid),
	COALESCE(pg_get_partkeydef(range_table.oid), ''),
	COALESCE(hash_table.relkind::text, ''),
	COALESCE(pg_get_expr(hash_table.relpartbound, hash_table.oid), '')
FROM pg_inherits ranges
JOIN pg_class range_table ON range_table.oid = ranges.inhrelid
LEFT JOIN pg_inherits buckets ON buckets.inhparent = range_table.oid
LEFT JOIN pg_class hash_table ON hash_table.oid = buckets.inhrelid
WHERE ranges.inhparent = $1::oid
`

var logPartitionHashBound = regexp.MustCompile(`^FOR VALUES WITH \(modulus ([0-9]+), remainder ([0-9]+)\)$`)

type logPartition struct {
	key        string
	modulus    int
	buckets    map[int]bool
	unexpected bool
}

func (part *logPartition) addBucket(kind, bound string) {
	fields := logPartitionHashBound.FindStringSubmatch(bound)
	if kind != "r" || fields == nil {
		part.unexpected = true
		return
	}
	modulus, modulusErr := strconv.Atoi(fields[1])
	bucket, bucketErr := strconv.Atoi(fields[2])
	if modulusErr != nil || bucketErr != nil || modulus < 1 || bucket < 0 || bucket >= modulus ||
		(part.modulus != 0 && part.modulus != modulus) || part.buckets[bucket] {
		part.unexpected = true
		return
	}
	part.modulus = modulus
	part.buckets[bucket] = true
}

func (part *logPartition) complete() bool {
	return !part.unexpected && part.key == "HASH (organization_id)" && part.modulus > 0 && len(part.buckets) == part.modulus
}

type sharedPartitionPlan struct {
	table        string
	key          string
	active       time.Time
	days         int
	futureRanges int
	formatBound  func(time.Time) string
}

func (plan sharedPartitionPlan) bounds(day time.Time) (name, bound string) {
	name = plan.table + "_" + day.Format("20060102")
	bound = fmt.Sprintf("FOR VALUES FROM ('%s') TO ('%s')", plan.formatBound(day), plan.formatBound(day.AddDate(0, 0, plan.days)))
	return
}

func readLogPartitions(ctx context.Context, tx pgx.Tx, oid uint32) (map[string]*logPartition, error) {
	rows, err := tx.Query(ctx, logPartitionCatalogSQL, oid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	partitions := make(map[string]*logPartition)
	for rows.Next() {
		var bound, key, kind, hash string
		if err := rows.Scan(&bound, &key, &kind, &hash); err != nil {
			return nil, err
		}
		part := partitions[bound]
		if part == nil {
			part = &logPartition{key: key, buckets: make(map[int]bool)}
			partitions[bound] = part
		}
		part.addBucket(kind, hash)
	}
	return partitions, rows.Err()
}

// ReconcileLogPartitions extends the daily logs and weekly hourly-statistics tables.
func ReconcileLogPartitions(ctx context.Context, db *pgxpool.Pool, now time.Time) (int, int, error) {
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monday := sharedPartitionMonday(now)
	daily := sharedPartitionPlan{
		table: "logs_logevent", key: "RANGE (id)", active: today, days: 1, futureRanges: 7,
		formatBound: func(day time.Time) string { return organizationLogTimeBound(day).String() },
	}
	weekly := weeklyStatisticPlan("projects_logprojecthourlystatistic", monday)
	days, dailyErr := reconcileSharedPartitionPlan(ctx, db, daily)
	weeks, weeklyErr := reconcileSharedPartitionPlan(ctx, db, weekly)
	return days, weeks, errors.Join(dailyErr, weeklyErr)
}

// ReconcileUptimePartitions extends the existing weekly uptime tables.
func ReconcileUptimePartitions(ctx context.Context, db *pgxpool.Pool, now time.Time) (int, int, error) {
	monday := sharedPartitionMonday(now)
	checks := sharedPartitionPlan{
		table: "uptime_monitorcheck", key: "RANGE (id)", active: monday, days: 7, futureRanges: 3,
		formatBound: func(day time.Time) string { return organizationLogTimeBound(day).String() },
	}
	statistics := weeklyStatisticPlan("uptime_uptimecheckhourlystatistic", monday)
	checkWeeks, checkErr := reconcileSharedPartitionPlan(ctx, db, checks)
	statWeeks, statErr := reconcileSharedPartitionPlan(ctx, db, statistics)
	return checkWeeks, statWeeks, errors.Join(checkErr, statErr)
}

func weeklyStatisticPlan(table string, monday time.Time) sharedPartitionPlan {
	return sharedPartitionPlan{
		table: table, key: "RANGE (date)", active: monday, days: 7, futureRanges: 4,
		formatBound: func(day time.Time) string { return day.Format("2006-01-02 15:04:05+00") },
	}
}

// ReconcileProjectPartitions extends the weekly project counters used by SDK ingestion.
func ReconcileProjectPartitions(ctx context.Context, db *pgxpool.Pool, now time.Time) (int, int, error) {
	monday := sharedPartitionMonday(now)
	issues := weeklyStatisticPlan("projects_issueeventprojecthourlystatistic", monday)
	transactions := weeklyStatisticPlan("projects_transactioneventprojecthourlystatistic", monday)
	issueWeeks, issueErr := reconcileSharedPartitionPlan(ctx, db, issues)
	transactionWeeks, transactionErr := reconcileSharedPartitionPlan(ctx, db, transactions)
	return issueWeeks, transactionWeeks, errors.Join(issueErr, transactionErr)
}

func sharedPartitionMonday(now time.Time) time.Time {
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
}

func reconcileSharedPartitionPlan(ctx context.Context, db *pgxpool.Pool, plan sharedPartitionPlan) (int, error) {
	var created int
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", sharedPartitionLock); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '1s'; SET LOCAL TIME ZONE 'UTC'; SET LOCAL DateStyle = 'ISO, YMD'"); err != nil {
			return err
		}
		var schema, key string
		var oid uint32
		if err := tx.QueryRow(ctx, `
			SELECT relation.oid, namespace.nspname, COALESCE(pg_get_partkeydef(relation.oid), '')
			FROM pg_class relation
			JOIN pg_namespace namespace ON namespace.oid = relation.relnamespace
			WHERE relation.oid = to_regclass($1)`, plan.table).Scan(&oid, &schema, &key); err != nil {
			return err
		}
		if key != plan.key {
			return errors.New("unexpected partition key")
		}
		existing, err := readLogPartitions(ctx, tx, oid)
		if err != nil {
			return err
		}
		_, activeBound := plan.bounds(plan.active)
		template := existing[activeBound]
		if template == nil || !template.complete() {
			var latestBound string
			for bound, part := range existing {
				if bound > latestBound && part.complete() {
					latestBound, template = bound, part
				}
			}
		}
		if template == nil || !template.complete() {
			return errors.New("no complete organization hash range is available")
		}
		root := pgx.Identifier{schema, plan.table}.Sanitize()
		end := plan.active.AddDate(0, 0, plan.days*plan.futureRanges)
		for day := plan.active.AddDate(0, 0, -plan.days); day.Before(end); day = day.AddDate(0, 0, plan.days) {
			name, bound := plan.bounds(day)
			if part := existing[bound]; part != nil {
				if !part.complete() {
					return fmt.Errorf("incomplete organization hash range for %s", name)
				}
				continue
			}
			rangeTable := pgx.Identifier{schema, name}.Sanitize()
			ddl := fmt.Sprintf("CREATE TABLE %s PARTITION OF %s %s PARTITION BY HASH (organization_id)", rangeTable, root, bound)
			if _, err := tx.Exec(ctx, ddl); err != nil {
				return err
			}
			for bucket := 0; bucket < template.modulus; bucket++ {
				child := pgx.Identifier{schema, name + "_h" + strconv.Itoa(bucket)}.Sanitize()
				ddl := fmt.Sprintf("CREATE TABLE %s PARTITION OF %s FOR VALUES WITH (MODULUS %d, REMAINDER %d)",
					child, rangeTable, template.modulus, bucket)
				if _, err := tx.Exec(ctx, ddl); err != nil {
					return err
				}
			}
			created++
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("maintain %s partitions: %w", plan.table, err)
	}
	return created, nil
}
