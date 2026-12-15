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

// $1 reports whether the configured SMTP relay is available. Leave a rule
// pending if any destination cannot be handled. An empty list uses team mail.
const projectAlertRecipientsSupportedSQL = `
 COALESCE((SELECT bool_and(r.recipient_type = 'webhook' OR
     ($1::boolean AND r.recipient_type = 'email' AND r.url = ''))
   FROM alerts_alertrecipient r WHERE r.alert_id = a.id), $1::boolean)
`

const projectAlertAutomaticScopeSQL = `
	FROM alerts_projectalert a
	JOIN projects_project p ON p.id = a.project_id AND NOT p.is_deleted
	JOIN organizations_ext_organization o ON o.id = p.organization_id AND NOT o.is_deleted
	WHERE a.quantity > 0 AND a.timespan_minutes > 0
		AND ` + projectAlertRecipientsSupportedSQL + `
`

const projectAlertAutomaticRulesSQL = "SELECT a.id " + projectAlertAutomaticScopeSQL + " ORDER BY a.id"
const projectAlertAutomaticLockSQL = `
	SELECT p.id, p.organization_id, a.quantity, a.timespan_minutes, a.environments
` + projectAlertAutomaticScopeSQL + ` AND a.id = $2 FOR UPDATE OF a SKIP LOCKED`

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
	SELECT n.id, p.id, p.name, o.id, o.slug,
		(SELECT jsonb_agg(jsonb_build_object('kind', r.recipient_type, 'url', r.url, 'tags', r.tags_to_add) ORDER BY r.id)
		 FROM alerts_alertrecipient r WHERE r.alert_id = a.id)
	FROM alerts_notification n
	JOIN alerts_projectalert a ON a.id = n.project_alert_id
	JOIN projects_project p ON p.id = a.project_id AND NOT p.is_deleted
	JOIN organizations_ext_organization o ON o.id = p.organization_id AND NOT o.is_deleted
	WHERE NOT n.is_sent AND a.id = $2 AND a.quantity > 0 AND a.timespan_minutes > 0
		AND ` + projectAlertRecipientsSupportedSQL + `
		AND NOT EXISTS (
			SELECT 1 FROM alerts_notification_issues link JOIN issue_events_issue i ON i.id = link.issue_id
			WHERE link.notification_id = n.id AND (i.project_id <> p.id OR i.type <> $3)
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
	WITH visible_issue AS (SELECT $1::bigint AS id, $2::bigint AS organization_id, $3::text[] AS tag_keys),
` + projectAlertIssueTagValuesSQL + `SELECT labels FROM issue_tags`

// RunProjectAlertWorker evaluates event-frequency rules for configured project destinations.
func RunProjectAlertWorker(ctx context.Context, db *pgxpool.Pool, publicURL url.URL, smtp *AccountEmailSMTP) {
	runProjectAlertWorker(ctx, db, publicURL, newProjectAlertWebhookClient(), smtp)
}

func runProjectAlertWorker(ctx context.Context, db *pgxpool.Pool, publicURL url.URL, client *http.Client, smtp *AccountEmailSMTP) {
	ticker := time.NewTicker(projectAlertWorkerInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := evaluateProjectAlerts(ctx, db, publicURL, client, smtp, now); err != nil && ctx.Err() == nil {
				slog.ErrorContext(ctx, "project alert evaluation failed", "error", err)
			}
		}
	}
}

func evaluateProjectAlerts(ctx context.Context, db *pgxpool.Pool, publicURL url.URL, client *http.Client, smtp *AccountEmailSMTP, now time.Time) error {
	rows, err := db.Query(ctx, projectAlertAutomaticRulesSQL, smtp != nil)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, id := range ids {
		err := queueProjectAlert(ctx, db, id, now, smtp != nil)
		if err == nil {
			err = deliverProjectAlert(ctx, db, publicURL, client, smtp, id)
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

func queueProjectAlert(ctx context.Context, db *pgxpool.Pool, ruleID int64, now time.Time, mailEnabled bool) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var projectID, orgID int64
		var quantity, minutes int16
		var environments []string
		err := tx.QueryRow(ctx, projectAlertAutomaticLockSQL, mailEnabled, ruleID).Scan(&projectID, &orgID, &quantity, &minutes, &environments)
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

func deliverProjectAlert(ctx context.Context, db *pgxpool.Pool, publicURL url.URL, client *http.Client, smtp *AccountEmailSMTP, ruleID int64) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var notificationID, projectID, orgID int64
		var projectName, orgSlug string
		var recipients []projectAlertTestDestination
		err := tx.QueryRow(ctx, projectAlertAutomaticPendingSQL, smtp != nil, ruleID, issueKindError).Scan(
			&notificationID, &projectID, &projectName, &orgID, &orgSlug, &recipients)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}

		email := len(recipients) == 0
		var hooks []projectAlertTestDestination
		for _, recipient := range recipients {
			switch recipient.Kind {
			case "email":
				email = true
			case "webhook":
				hooks = append(hooks, recipient)
			}
		}
		if email && smtp != nil {
			if err := sendAlertEmails(ctx, tx, smtp, publicURL, notificationID, projectID, orgID, orgSlug, projectName); err != nil {
				return err
			}
		}
		if len(hooks) > 0 {
			keys := slices.Clone(projectAlertStandardTags)
			for _, recipient := range hooks {
				keys = append(keys, recipient.Tags...)
			}
			issues, total, err := projectAlertNotificationIssues(ctx, tx, notificationID, projectID, orgID, orgSlug, keys)
			if err != nil {
				return err
			}
			for _, recipient := range hooks {
				if len(issues) == 0 {
					break
				}
				message := projectAlertNotificationMessage(publicURL, projectName, recipient.Tags, issues, total)
				sent := sendProjectAlertWebhook(ctx, client, recipient.URL, message)
				if err := ctx.Err(); err != nil {
					return err
				}
				if !sent {
					slog.WarnContext(ctx, "project alert webhook request did not receive a response", "rule_id", ruleID, "notification_id", notificationID)
				}
			}
		}
		// Existing notifications record that the delivery attempt finished.
		_, err = tx.Exec(ctx, "UPDATE alerts_notification SET is_sent = true WHERE id = $1", notificationID)
		return err
	})
}

func projectAlertNotificationIssues(ctx context.Context, tx pgx.Tx, notificationID, projectID, orgID int64,
	orgSlug string, tagKeys []string,
) ([]projectAlertTestIssue, int64, error) {
	rows, err := tx.Query(ctx, projectAlertAutomaticIssuesSQL, notificationID, projectID, orgID, issueKindError, projectAlertAttachmentLimit)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	issues, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (projectAlertTestIssue, error) {
		issue := projectAlertTestIssue{Organization: orgSlug}
		err := row.Scan(&issue.ID, &issue.Title, &issue.Culprit, &issue.Level, &total)
		return issue, err
	})
	if err != nil {
		return nil, 0, err
	}

	for i := range issues {
		issue := &issues[i]
		if err := tx.QueryRow(ctx, projectAlertAutomaticTagsSQL, issue.ID, orgID, tagKeys).Scan(&issue.Tags); err != nil {
			return nil, 0, err
		}
	}
	return issues, total, nil
}

func projectAlertNotificationMessage(publicURL url.URL, projectName string, requestedTags []string,
	issues []projectAlertTestIssue, total int64,
) projectAlertTestMessage {
	message := projectAlertTestMessage{}
	for _, issue := range issues {
		issueMessage := projectAlertWebhookMessage(publicURL, projectName, requestedTags, &issue)
		message.Text = issueMessage.Text
		message.Attachments = append(message.Attachments, issueMessage.Attachments...)
	}
	if total > 1 {
		message.Text += fmt.Sprintf(" (%d issues)", total)
	}
	return message
}
