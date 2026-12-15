package portal

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type heartbeatChange struct {
	MonitorID int64
	Up        bool
	Checked   time.Time
}

// HeartbeatMail keeps SMTP latency outside the scheduler's one-second
// transaction and the public check-in request. Only committed changes enter it.
type HeartbeatMail struct {
	pending chan heartbeatChange
	smtp    *AccountEmailSMTP
	origin  url.URL
}

func NewHeartbeatMail(smtp *AccountEmailSMTP, origin url.URL) *HeartbeatMail {
	if smtp == nil {
		return nil
	}
	return &HeartbeatMail{pending: make(chan heartbeatChange, 256), smtp: smtp, origin: origin}
}

func (m *HeartbeatMail) enqueue(change heartbeatChange) {
	if m == nil {
		return
	}
	select {
	case m.pending <- change:
	default:
		slog.Warn("heartbeat email queue full", "monitor_id", change.MonitorID)
	}
}

func (m *HeartbeatMail) Run(ctx context.Context, db *pgxpool.Pool) {
	if m == nil {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case change := <-m.pending:
			if err := m.deliver(ctx, db, change); err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "heartbeat email delivery failed", "monitor_id", change.MonitorID)
			}
		}
	}
}

const heartbeatMailSQL = `
 SELECT m.name, o.slug, p.id, o.id, r.id
 FROM uptime_monitor m
 JOIN organizations_ext_organization o ON o.id=m.organization_id AND NOT o.is_deleted
 JOIN projects_project p ON p.id=m.project_id AND p.organization_id=o.id AND NOT p.is_deleted
 LEFT JOIN environments_environment e ON e.id=m.environment_id AND e.organization_id=o.id
 JOIN alerts_projectalert a ON a.project_id=p.id AND a.uptime
 JOIN alerts_alertrecipient r ON r.alert_id=a.id AND r.recipient_type='email'
 WHERE m.id=$1 AND m.monitor_type='Heartbeat'
 AND (cardinality(a.environments)=0 OR e.name=ANY(a.environments))
 ORDER BY r.id`

type heartbeatDestination struct {
	Name, Org                     string
	ProjectID, OrgID, RecipientID int64
}

func (m *HeartbeatMail) deliver(ctx context.Context, db *pgxpool.Pool, change heartbeatChange) error {
	rows, err := db.Query(ctx, heartbeatMailSQL, change.MonitorID)
	if err != nil {
		return err
	}
	targets, err := pgx.CollectRows(rows, pgx.RowToStructByPos[heartbeatDestination])
	if err != nil || len(targets) == 0 {
		return err
	}
	target := targets[0]
	rows, err = db.Query(ctx, alertSubscribersSQL, target.ProjectID, target.OrgID)
	if err != nil {
		return err
	}
	subscribers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	status := "is down"
	if change.Up {
		status = "is back up"
	}
	title := strings.Join(strings.Fields(target.Name), " ") + " " + status
	link := m.origin.JoinPath(url.PathEscape(target.Org), "uptime-monitors", strconv.FormatInt(change.MonitorID, 10))
	prefs := m.origin.JoinPath(accountNotificationsPortalPath)
	body := fmt.Sprintf("%s\nWhen: %s\n\n%s\n\nNotification settings\n%s\n", title, change.Checked.UTC().Format(time.RFC3339Nano), link.String(), prefs.String())
	subject := mime.QEncoding.Encode("UTF-8", "GoodSentry: "+title)
	var failed error
	for range targets {
		for _, address := range subscribers {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := m.smtp.sendMessage(ctx, address, subject, body); err != nil {
				failed = err
			}
		}
	}
	return failed
}
