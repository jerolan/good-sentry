# Resolve, reopen and ignore an issue

GlitchTip v7.0.0 exposes manual issue status changes. A new occurrence reopens an issue resolved without a release condition. The same transition keeps the issue ID and prior occurrences. [Issue status API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py) · [Ingest recurrence](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/process_event.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) observed the pinned reference resolve issue `7`. A repeated Go SDK exception reopened that same issue with two occurrences. After the reference marked it resolved again, the previous GoodSentry build did not expose the issue state.

GoodSentry image `sha256:3043af9db1449a9a471401e642878d1e4a65f9eabfe965d727a6396ef8daaeb3` read the resolved issue from the same PostgreSQL database. Its operator reopened it manually, ignored it, then received a third occurrence. The issue stayed ignored. After another resolution, replaying the third event ID left the status and count intact, while new SDK event `7af2cf0e5cd94a14a08ee4d313995c72` reopened it. The shared read-only account was denied a status write in a separate fixture.

GoodSentry left issue `7` resolved with four occurrences. After the switch back, GlitchTip read all four and reopened it on SDK event `765835c1a5594c4d8a8696fec39f6457`. Both products used the same URL and DSN with one writer at a time.

The native smoke kept a retried event from reopening a resolved issue and preserved ignored status and occurrences after restart. A separate upgrade from `c37234c` preserved the original native DSN, error, CSP, browser context and feedback. The new version resolved the original issue, the preceding binary ingested recurrence `bd7012959eda44a3b94cb070daa0f4d8`, and the new version read the same issue as reopened.

The proof covers manual resolution without a release condition. Release-specific status and notification effects continue in the release and alert flows.
