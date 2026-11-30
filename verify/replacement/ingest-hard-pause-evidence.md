# Honor a complete project or organization ingestion pause

GlitchTip v7.0.0 pauses intake when a project or organization has a throttle rate of 100, or when an organization is configured to stop accepting events. The temporary rejection uses HTTP 429 and a `Retry-After` value of 600 seconds. The envelope endpoint returns a short text response. Store and CSP return the JSON retry message. [Pinned project authorization](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/authentication.py) · [Pinned retry responses](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/api/api.py)

GoodSentry reads the setting from the same shared project and organization as the active DSN. The three intake paths reject the request before parsing or saving an occurrence. The fixture checks each combination by its public status, media type, response body and retry interval. It also checks the earlier event in each paused project, an empty result for new rejected records and successful capture in an active control project. Partial rates and per-key quotas remain in [#33](https://github.com/jerolan/good-sentry/issues/33).

On November 30, 2026, the previous candidate accepted an envelope while the reference project was paused. The verified candidate and GlitchTip returned the same rejection for all nine combinations. Each paused project retained its original issue and occurrence. The active control project accepted one occurrence from each service. GlitchTip confirmed them after it resumed on the same PostgreSQL 18.7 container, public URL and DSN. The native regression smoke passed. The storage layout is unchanged.

The shared replacement candidate image digest was `sha256:fa482091527d9fb8e4c2e1f8e1215d3b42d9e996c979703cb6621e960aa35372`.
