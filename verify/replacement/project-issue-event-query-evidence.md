# Open a project issue by SDK or server event UUID

Pinned GlitchTip v7.0.0 found the issue owning an SDK UUID and server UUIDv7. Compact and standard hyphenated UUIDs worked, including uppercase. The list returned a lowercase compact `matchingEventId`. A recognized UUID set `X-Sentry-Direct-Hit: 1` for both hits and empty results. The pinned service intersected the query with numeric issue IDs and environment, kept project and organization scope, and enforced event token permissions. [Pinned project route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L692)

GoodSentry baseline 81eeb418441ea2e78c59cf7d2c7211f50045a0ff returned HTTP 422 to the same authorized SDK UUID query. Focused candidate sha256:b24972fc040353f76bc5297e7148d7d28e4b8b4372fde5d447eaa15cd3784021 reproduced the pinned response for original SDK and server events. The candidate captured a new ordinary SDK event. Both services returned the same issue summary by both UUIDs after switching back to GlitchTip with one unchanged PostgreSQL container, public URL and SDK DSN.

The tracked replacement suite checks both UUID forms for a reference event and a candidate event, including environment and cross-project exclusions. Searching by an issue's short ID through the list and structured text predicates have separate acceptance criteria.
