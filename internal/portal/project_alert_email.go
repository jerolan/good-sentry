package portal

import (
	"context"
	"fmt"
	"log/slog"
	"mime"
	"net/url"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// A team member may be linked through more than one team. A project
// preference overrides the account default for just that project.
const alertSubscribersSQL = `
 SELECT DISTINCT u.email
 FROM teams_team_projects tp
 JOIN teams_team_members tm ON tm.team_id = tp.team_id
 JOIN organizations_ext_organizationuser m ON m.id = tm.organizationuser_id
 JOIN users_user u ON u.id = m.user_id
 LEFT JOIN projects_userprojectalert pref ON pref.user_id = u.id AND pref.project_id = tp.project_id
 WHERE tp.project_id = $1 AND m.organization_id = $2 AND u.is_active
 AND COALESCE(pref.status = 1, u.subscribe_by_default)
 ORDER BY u.email`

type alertEmailIssue struct {
	ID    int64
	Title string
}

func sendAlertEmails(ctx context.Context, tx pgx.Tx, smtp *AccountEmailSMTP, publicURL url.URL,
	notificationID, projectID, orgID int64, orgSlug, projectName string) error {
	rows, err := tx.Query(ctx, alertSubscribersSQL, projectID, orgID)
	if err != nil {
		return err
	}
	subscribers, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(subscribers) == 0 {
		return err
	}
	// Email lists every linked issue, independent of the webhook attachment limit.
	rows, err = tx.Query(ctx, `
 SELECT i.id,i.title FROM alerts_notification_issues link
 JOIN issue_events_issue i ON i.id=link.issue_id
 WHERE link.notification_id=$1 AND i.project_id=$2 AND NOT i.is_deleted AND i.type=$3
 ORDER BY i.id`, notificationID, projectID, issueKindError)
	if err != nil {
		return err
	}
	issues, err := pgx.CollectRows(rows, pgx.RowToStructByPos[alertEmailIssue])
	if err != nil || len(issues) == 0 {
		return err
	}
	subject, body := alertEmailMessage(publicURL, orgSlug, projectName, projectID, issues)
	for _, address := range subscribers {
		if err := smtp.sendMessage(ctx, address, subject, body); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.WarnContext(ctx, "project alert email delivery failed", "notification_id", notificationID)
		}
	}
	return nil
}

func alertEmailMessage(origin url.URL, orgSlug, project string, projectID int64, issues []alertEmailIssue) (string, string) {
	subject := fmt.Sprintf("%d errors reported in %s", len(issues), project)
	if len(issues) == 1 {
		subject = fmt.Sprintf("Error in %s: %s", project, issues[0].Title)
	}
	subject = strings.Join(strings.Fields(subject), " ")
	var body strings.Builder
	fmt.Fprintf(&body, "GoodSentry · %s\n\n", project)
	for _, issue := range issues {
		link := origin.JoinPath(url.PathEscape(orgSlug), "issues", strconv.FormatInt(issue.ID, 10))
		fmt.Fprintf(&body, "%s\n%s\n\n", issue.Title, link.String())
	}
	fmt.Fprintf(&body, "View project %s at %s\n", project, origin.JoinPath("projects", strconv.FormatInt(projectID, 10)).String())
	return mime.QEncoding.Encode("UTF-8", subject), body.String()
}
