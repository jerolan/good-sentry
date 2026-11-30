# Read an issue's organization-scoped tag summary

GlitchTip v7.0.0 exposes `GET /api/0/organizations/{organization}/issues/{issue}/tags/`. It sums daily aggregates for each tag key and value. It ranks those groups by count, keeps up to 100,000 groups across the response, and reports each key's unique-value count, total counts, and individual values. The optional `key` selects one exact key. [Pinned endpoint and aggregation](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py)

GoodSentry reads the shared aggregate rows for the same issue. It accepts an active existing Bearer token with any one of `event:read`, `event:write`, and `event:admin`, with membership in the organization that owns the issue and project. Organization slugs and numeric IDs both resolve. The response uses the tag key and value as tie-breakers for repeatable results. This increment covers the organization-scoped Bearer API. The legacy global route and portal tag controls remain under [issue triage](https://github.com/jerolan/good-sentry/issues/15).

On November 30, 2026, GlitchTip returned the whole tag summary for two existing SDK occurrences. GoodSentry returned the same summary, including per-value counts and totals. The smoke also checked each event scope separately, wrong organization and membership, missing or revoked credentials, insufficient scope, and known, empty and unknown tag keys. For an authorized issue, malformed key syntax produces HTTP 400.

Another SDK occurrence in a third environment and a retry produced one additional environment value with count one. GlitchTip returned the same whole summary after the switch back. Both services used one PostgreSQL 18.7 container, URL, and SDK DSN. The native regression smoke also passed. This increment adds no migration.

Candidate image digest from the replacement run: `sha256:162696ae997ee86f75cffb5dc749d20a240607b84a2b629ac53a26e7b5b49ff7`.
