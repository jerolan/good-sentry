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

const dailyLogTable = "logs_logevent"
const dailyLogPartitionLock int64 = 628803782938928137
const dailyLogCatalogSQL = `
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

var dailyLogHashBound = regexp.MustCompile(`^FOR VALUES WITH \(modulus ([0-9]+), remainder ([0-9]+)\)$`)

type dailyLogPartition struct {
	key        string
	modulus    int
	buckets    map[int]bool
	unexpected bool
}

func (part *dailyLogPartition) addBucket(kind, bound string) {
	fields := dailyLogHashBound.FindStringSubmatch(bound)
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

func (part *dailyLogPartition) complete() bool {
	return !part.unexpected && part.key == "HASH (organization_id)" && part.modulus > 0 && len(part.buckets) == part.modulus
}

func dailyLogRange(day time.Time) (name, bound string) {
	name = dailyLogTable + "_" + day.Format("20060102")
	lower := organizationLogTimeBound(day).String()
	upper := organizationLogTimeBound(day.AddDate(0, 0, 1)).String()
	bound = fmt.Sprintf("FOR VALUES FROM ('%s') TO ('%s')", lower, upper)
	return
}

func readDailyLogPartitions(ctx context.Context, tx pgx.Tx, oid uint32) (map[string]*dailyLogPartition, error) {
	rows, err := tx.Query(ctx, dailyLogCatalogSQL, oid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	partitions := make(map[string]*dailyLogPartition)
	for rows.Next() {
		var bound, key, kind, hash string
		if err := rows.Scan(&bound, &key, &kind, &hash); err != nil {
			return nil, err
		}
		part := partitions[bound]
		if part == nil {
			part = &dailyLogPartition{key: key, buckets: make(map[int]bool)}
			partitions[bound] = part
		}
		part.addBucket(kind, hash)
	}
	return partitions, rows.Err()
}

// ReconcileGlitchTipLogDays extends the existing UTC log table without altering any range or row.
func ReconcileGlitchTipLogDays(ctx context.Context, db *pgxpool.Pool, now time.Time) (int, error) {
	now = now.UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var created int
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", dailyLogPartitionLock); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '1s'"); err != nil {
			return err
		}
		var schema, key string
		var oid uint32
		if err := tx.QueryRow(ctx, `
			SELECT relation.oid, namespace.nspname, COALESCE(pg_get_partkeydef(relation.oid), '')
			FROM pg_class relation
			JOIN pg_namespace namespace ON namespace.oid = relation.relnamespace
			WHERE relation.oid = to_regclass('logs_logevent')`).Scan(&oid, &schema, &key); err != nil {
			return err
		}
		if key != "RANGE (id)" {
			return errors.New("unexpected log partition key")
		}
		existing, err := readDailyLogPartitions(ctx, tx, oid)
		if err != nil {
			return err
		}
		_, todayBound := dailyLogRange(today)
		template := existing[todayBound]
		if template == nil || !template.complete() {
			var latestBound string
			for bound, part := range existing {
				if bound > latestBound && part.complete() {
					latestBound, template = bound, part
				}
			}
		}
		if template == nil || !template.complete() {
			return errors.New("no complete log organization hash range is available")
		}
		root := pgx.Identifier{schema, dailyLogTable}.Sanitize()
		for day := today.AddDate(0, 0, -1); day.Before(today.AddDate(0, 0, 7)); day = day.AddDate(0, 0, 1) {
			name, bound := dailyLogRange(day)
			if part := existing[bound]; part != nil {
				if !part.complete() {
					return fmt.Errorf("incomplete log hash range for %s", name)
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
		return 0, err
	}
	return created, nil
}
