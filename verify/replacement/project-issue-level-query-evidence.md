# Filter project issues by stored severity

Pinned GlitchTip v7.0.0 filtered `GET /api/0/projects/{org}/{project}/issues/` using the severity stored in the issue index. It selected the warning, error and fatal fixtures by severity, accepted optional quotes, and combined a leading severity with a basic status or following words. Environment and ID selection stayed in effect and the totals remained project-scoped. Unrecognized severity values and uppercase spellings returned no matches. [Pinned predicate](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L194)

GoodSentry baseline 806abfbef8451d54c9b10abe36fd1e8429b5fa32 returned 422 to the authorized warning query. Focused candidate sha256:db83165fc5bee076cc7b14f1f599a1437bddf3d92baf741953d2678fb1bf109e returned the same original summaries and accepted an ordinary SDK-shaped fatal event. GoodSentry and returning GlitchTip found the same fatal issue by severity, status and words on the unchanged PostgreSQL container, public URL and SDK DSN.

The tracked replay exercises representative severities and filter intersections for both services. Repeated structured keys, tag presence and tag values have separate acceptance criteria.
