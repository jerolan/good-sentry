# Sort project issues by occurrence count

Pinned GlitchTip v7.0.0 sorted three issues with distinct occurrence counts in each direction. It emitted decimal cursor positions and paged back and forward with project scope, whole-issue counts, status, severity and environment filters. [Pinned sorts](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L68) · [Pinned pagination](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/glitchtip/api/pagination.py#L90)

GoodSentry baseline 5ccb288d31d9a4b9ca0af57bee40a1105fe53dcb returned 422 for count ordering. Focused candidate sha256:392a88601d35327c36813329d08cce0a0d9a9f9ce3e8f29c241fed1516e34267 followed both reference cursor directions. Recurring SDK events increased the original issue's count from one to four without changing its first-seen date. Returning GlitchTip followed the candidate cursors and found the same order and events on the unchanged PostgreSQL container, public URL and SDK DSN.

The tracked replay checks the two orders and cursor directions before and after recurrence. Cross-service cursor exchange was measured with distinct counts. Tied counts and priority ordering have separate acceptance criteria.
