package portal

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const projectAlertWorkerInterval = time.Minute
const projectAlertAttachmentLimit = 3

const projectAlertAutomaticScopeSQL = `
	FROM alerts_projectalert a
	JOIN projects_project p ON p.id = a.project_id AND NOT p.is_deleted
	JOIN organizations_ext_organization o ON o.id = p.organization_id AND NOT o.is_deleted
	JOIN alerts_alertrecipient r ON r.alert_id = a.id AND r.recipient_type = 'webhook'
	WHERE a.quantity > 0 AND a.timespan_minutes > 0
		AND NOT EXISTS (SELECT 1 FROM alerts_alertrecipient other WHERE other.alert_id = a.id AND other.id <> r.id)
`

const projectAlertAutomaticRulesSQL = "SELECT a.id " + projectAlertAutomaticScopeSQL + " ORDER BY a.id"
const projectAlertAutomaticLockSQL = `
	SELECT p.id, p.organization_id, a.quantity, a.timespan_minutes, a.environments
` + projectAlertAutomaticScopeSQL + ` AND a.id = $1 FOR UPDATE OF a SKIP LOCKED`

const projectAlertAutomaticCreateSQL = `
	WITH eligible AS MATERIALIZED (
		SELECT i.id
		FROM issue_events_issue i
		JOIN issue_events_issueevent event ON event.issue_id = i.id AND event.organization_id = $2
		WHERE i.project_id = $1 AND NOT i.is_deleted AND i.type = $6 AND event.id >= $3
			AND (COALESCE(cardinality($4::text[]), 0) = 0 OR event.tags->>'environment' = ANY($4::text[]))
			AND NOT EXISTS (
				SELECT 1 FROM alerts_notification_issues link
				JOIN alerts_notification n ON n.id = link.notification_id
				WHERE n.project_alert_id = $5 AND link.issue_id = i.id
			)
		GROUP BY i.id
		HAVING count(event.id) >= $7
	), created AS (
		INSERT INTO alerts_notification (project_alert_id, created, is_sent)
		SELECT $5, now(), false WHERE EXISTS (SELECT 1 FROM eligible)
		RETURNING id
	)
	INSERT INTO alerts_notification_issues (notification_id, issue_id)
	SELECT created.id, eligible.id FROM created CROSS JOIN eligible
`

const projectAlertAutomaticPendingSQL = `
	SELECT n.id, p.id, p.name, r.url, r.tags_to_add, o.id, o.slug
	FROM alerts_notification n
	JOIN alerts_projectalert a ON a.id = n.project_alert_id
	JOIN projects_project p ON p.id = a.project_id AND NOT p.is_deleted
	JOIN organizations_ext_organization o ON o.id = p.organization_id AND NOT o.is_deleted
	JOIN alerts_alertrecipient r ON r.alert_id = a.id AND r.recipient_type = 'webhook'
	WHERE NOT n.is_sent AND a.id = $1 AND a.quantity > 0 AND a.timespan_minutes > 0
		AND NOT EXISTS (SELECT 1 FROM alerts_alertrecipient other WHERE other.alert_id = a.id AND other.id <> r.id)
		AND NOT EXISTS (
			SELECT 1 FROM alerts_notification_issues link JOIN issue_events_issue i ON i.id = link.issue_id
			WHERE link.notification_id = n.id AND (i.project_id <> p.id OR i.type <> $2)
		)
	ORDER BY n.id LIMIT 1 FOR UPDATE OF n SKIP LOCKED
`

const projectAlertAutomaticIssuesSQL = `
	SELECT i.id, i.title, i.culprit, observed.level, count(*) OVER ()
	FROM alerts_notification_issues link
	JOIN issue_events_issue i ON i.id = link.issue_id AND i.project_id = $2 AND NOT i.is_deleted
	JOIN issue_events_issueindex observed ON observed.issue_id = i.id AND observed.organization_id = $3
	WHERE link.notification_id = $1 AND i.type = $4
	ORDER BY i.id LIMIT $5
`

const projectAlertAutomaticTagsSQL = `
	WITH visible_issue AS (SELECT $1::bigint AS id, $2::bigint AS organization_id)
` + projectAlertIssueTagValuesSQL + `
	WHERE k.key = ANY($3::text[])
	ORDER BY k.key, t.date DESC, t.count DESC, v.value
`

// RunProjectAlertWorker evaluates event-frequency rules for generic webhooks in the shared database.
func RunProjectAlertWorker(ctx context.Context, db *pgxpool.Pool, publicURL url.URL) {
	runProjectAlertWorker(ctx, db, publicURL, newProjectAlertWebhookClient())
}

func runProjectAlertWorker(ctx context.Context, db *pgxpool.Pool, publicURL url.URL, client *http.Client) {
	ticker := time.NewTicker(projectAlertWorkerInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := evaluateProjectAlerts(ctx, db, publicURL, client, now); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "project alert evaluation failed", "error", err)
			}
		}
	}
}

func evaluateProjectAlerts(ctx context.Context, db *pgxpool.Pool, publicURL url.URL, client *http.Client, now time.Time) error {
	rows, err := db.Query(ctx, projectAlertAutomaticRulesSQL)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		err := queueProjectAlert(ctx, db, id, now)
		if err == nil {
			err = deliverProjectAlert(ctx, db, publicURL, client, id)
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.ErrorContext(ctx, "project alert failed", "rule_id", id, "error", err)
		}
	}
	return nil
}

func queueProjectAlert(ctx context.Context, db *pgxpool.Pool, ruleID int64, now time.Time) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var projectID, orgID int64
		var quantity, minutes int16
		var environments []string
		err := tx.QueryRow(ctx, projectAlertAutomaticLockSQL, ruleID).Scan(&projectID, &orgID, &quantity, &minutes, &environments)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		start := organizationLogTimeBound(now.Add(-time.Duration(minutes) * time.Minute))
		_, err = tx.Exec(ctx, projectAlertAutomaticCreateSQL, projectID, orgID, start, environments, ruleID, issueKindError, quantity)
		return err
	})
}

func deliverProjectAlert(ctx context.Context, db *pgxpool.Pool, publicURL url.URL, client *http.Client, ruleID int64) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var notificationID, projectID, orgID int64
		var projectName, orgSlug string
		var recipient projectAlertTestDestination
		err := tx.QueryRow(ctx, projectAlertAutomaticPendingSQL, ruleID, issueKindError).Scan(
			&notificationID, &projectID, &projectName, &recipient.URL, &recipient.Tags, &orgID, &orgSlug)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		message, err := projectAlertNotificationMessage(ctx, tx, publicURL, notificationID, projectID, orgID, projectName, orgSlug, recipient.Tags)
		if err != nil {
			return err
		}
		if len(message.Attachments) > 0 && !sendProjectAlertWebhook(ctx, client, recipient.URL, message) && ctx.Err() == nil {
			slog.WarnContext(ctx, "project alert webhook request did not receive a response", "rule_id", ruleID, "notification_id", notificationID)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// Existing notifications record that the delivery attempt finished.
		_, err = tx.Exec(ctx, "UPDATE alerts_notification SET is_sent = true WHERE id = $1", notificationID)
		return err
	})
}

func projectAlertNotificationMessage(ctx context.Context, tx pgx.Tx, publicURL url.URL,
	notificationID, projectID, orgID int64, projectName, orgSlug string, requestedTags []string,
) (projectAlertTestMessage, error) {
	rows, err := tx.Query(ctx, projectAlertAutomaticIssuesSQL, notificationID, projectID, orgID, issueKindError, projectAlertAttachmentLimit)
	if err != nil {
		return projectAlertTestMessage{}, err
	}
	var total int64
	issues, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (projectAlertTestIssue, error) {
		issue := projectAlertTestIssue{Organization: orgSlug, Tags: make(map[string]string)}
		err := row.Scan(&issue.ID, &issue.Title, &issue.Culprit, &issue.Level, &total)
		return issue, err
	})
	if err != nil {
		return projectAlertTestMessage{}, err
	}

	message := projectAlertTestMessage{}
	tagKeys := slices.Concat(projectAlertStandardTags, requestedTags)
	for _, issue := range issues {
		rows, err := tx.Query(ctx, projectAlertAutomaticTagsSQL, issue.ID, orgID, tagKeys)
		if err != nil {
			return projectAlertTestMessage{}, err
		}
		var key, value string
		if _, err := pgx.ForEachRow(rows, []any{&key, &value}, func() error {
			issue.Tags[key] = value
			return nil
		}); err != nil {
			return projectAlertTestMessage{}, err
		}
		issueMessage := projectAlertWebhookMessage(publicURL, projectName, requestedTags, &issue)
		message.Text = issueMessage.Text
		message.Attachments = append(message.Attachments, issueMessage.Attachments...)
	}
	if total > 1 {
		message.Text += fmt.Sprintf(" (%d issues)", total)
	}
	return message, nil
}
