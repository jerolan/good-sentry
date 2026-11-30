# Honor existing partial intake rates

The pinned GlitchTip v7.0.0 image accepted some requests and rejected others at project rate 43, organization rate 40, and with both configured. The previous GoodSentry build accepted all 30 requests at project rate 43. The pinned source checks the two rates independently and calculates `Retry-After` from the higher rate. GoodSentry reads those existing settings with the active project key and applies them before decoding the request. [Pinned intake contract](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/authentication.py)

| Configured rates | Reference accepted | GoodSentry accepted | Retry-After on HTTP 429 |
| --- | ---: | ---: | ---: |
| Project 43 | 13 of 30 | 15 of 30 | 115 seconds |
| Organization 40 | 16 of 30 | 22 of 30 | 97 seconds |
| Organization 40 and project 43 | 10 of 30 | 10 of 30 | 115 seconds |

The November 30, 2026 replay used ordinary envelope, store, and CSP submissions. Both services rejected requests on each transport with the established transport-specific response body and media type. GoodSentry read the baseline and reference captures, then added its accepted captures. After switching back, GlitchTip read the exact accepted captures by ID on the same PostgreSQL 18.7 container, URL, and DSN. The project totals matched the accepted requests and the pre-throttle baseline. The counts are one sample from each service. The independent sampling rule comes from the pinned source and code review.

Full pause and unthrottled native intake also passed. This change reads existing shared settings. Editing rates, per-key configuration, and exact body limits have separate coverage work in [#33](https://github.com/jerolan/good-sentry/issues/33) and [#37](https://github.com/jerolan/good-sentry/issues/37).

The shared replacement candidate image digest was `sha256:b34e8382e6e413d4c477078a383c3935fcfd913251adec4b237a668970ab1b16`.
