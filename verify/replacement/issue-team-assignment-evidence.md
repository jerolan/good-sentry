# Assign an issue to an organization team

GlitchTip v7.0.0 accepts `assignedTo: "team:<slug>"` and clears an assignment on explicit null. The team belongs to the issue's organization. A team can be assigned even if it has no direct link to the project. The update changes the assignee while preserving issue status and occurrences. [Pinned issue update](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py)

GoodSentry displays the current team or person and offers organization teams to the installation operator. A current person assignment requires the operator to choose a team or explicitly choose Unassigned. Missing and empty choices preserve the assignment. Selecting a foreign team is rejected.

The native smoke assigns, clears, and reassigns the default team. It verifies the saved team, status, and event links after restart. A native v14 to v15 upgrade from `7585272` preserved the pre-existing issue, its ignored status, captured occurrence, DSN, feedback, and browser and CSP data before adding the new assignment.

On 2026-11-30 UTC, the [replacement runner](replacement.sh) read the pre-existing assignments in GoodSentry image `sha256:b927da943b23f8e20fd28b32517cc17b16460bac1342350f04166613e9fd9872`. The operator changed one issue to another team and explicitly cleared the other. A foreign team and a scoped read account were denied. A separate issue retained its existing person when the form was missing a choice and became unassigned only after an explicit selection.

GlitchTip read the new team and both explicit clears, with the original issue status and event IDs. The PostgreSQL container, public URL and SDK DSN stayed the same, with only one service writing at a time.
