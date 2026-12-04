# Convert an existing HTTP GET monitor to Ping

- **Documented.** Ping probes with HEAD. GET uses expected status and response
  text. The pinned monitor PUT accepts both response fields and saves the
  supplied values on the existing monitor. [Uptime guide](https://glitchtip.com/documentation/uptime-monitoring/) · [Pinned input schema](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/schema.py) · [Pinned uptime API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/api.py#L415)
- **Reference observed.** On 2026-12-04 UTC, GlitchTip v7.0.0
  (image `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) accepted GET-to-Ping PUTs with the previous expected
  status 200 and body text or with explicit null status and empty text.
  The settings read returned the values sent in each case. Omitting either
  field returned 422. The loopback responder observed an initial GET and a
  subsequent HEAD returning 503 for each accepted conversion. Both HEAD
  checks were up, including the one with the previous GET expectations
  still stored.
- **Candidate verified.** The locally packaged Go 1.27.4 image `sha256:adfa05444472a544478b0810d5fdfbedc212cf09d2672f29cf049e7d2e02b7d6`
  built from this change atop `6510ac89a326d39afef959fcfe5a7e33847c1240` converted two GET monitors created
  by GlitchTip. It preserved echoed values on one monitor and cleared
  them on the other. A read-only token received 403, a token from another
  organization received 404, and omitting either response field received
  422. Each denied request left settings and history intact. The IDs,
  creation times, URLs, and 24-hour intervals survived both conversions.
  With the opt-in worker enabled, the next check succeeded on HEAD 503.
  The fixture timed out GET after the edit, so a further GET could
  not account for the successful checks.

The [monitor fixture](get-to-ping.py) verified the original GET and new HEAD
checks on four converted monitors, two per implementation. Returning
GlitchTip read all four monitors and their checks. The focused replay used
one PostgreSQL 18.7 container, one loopback origin, and the same SDK DSN,
with one app active at a time. The Sentry Go 0.50.0 fixture (tree `936c46ee5209eb33c73a9a730a73882c95cdeeea`)
sent `0b200cd0a4374dd991d1cf6aaf2b86ae` on GlitchTip and `f66830e0d5f848a6a3f90f13775d753a` on GoodSentry.
The authenticated API verified the event IDs, exception and named stack frame.
The control project returned 404 and returning GlitchTip read both events.
The [full replacement runner](replacement.sh) exercises this flow in CI.
It reuses the scoped accounts from the preceding Ping-to-GET fixture to
stay within GlitchTip's signup rate limit.
