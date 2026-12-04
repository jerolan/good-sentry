# Convert an existing monitor between Ping and HTTP POST

- **Documented.** GlitchTip Ping probes with HEAD. An HTTP POST monitor
  checks the expected response. The pinned organization PUT saves the
  supplied fields on the existing monitor. [Uptime guide](https://glitchtip.com/documentation/uptime-monitoring/) · [Pinned input schema](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/schema.py) · [Pinned monitor PUT](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/api.py#L415)
- **Reference observed.** On 2026-12-04 UTC, GlitchTip v7.0.0
  (image `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) accepted both directions through PUT with
  project write access. Ping to POST saved expected status 202 and the
  expected response text, then recorded a successful empty POST. POST to
  Ping either kept the supplied response values or cleared them when sent
  as null and empty text. The next HEAD recorded HTTP 503 as reachable in
  both cases. Omission of either response field returned 422, as did a
  null expected status for POST. A read-only token received 403 and a
  token from another organization received 404. The rejected edits left
  settings and history intact.
- **Candidate verified.** The locally packaged Go 1.27.4 image `sha256:0eef2f663417c30168ffd7aaceee96ab8530b610cb2219abb5d5b0ead183c4f3`,
  built from this change atop `b90b6f80d18852c0fef7df9246b71341424e379c`, converted three additional
  monitors seeded by GlitchTip. It reproduced the same validation,
  permissions, and response field handling. For every successful edit,
  the ID, creation time, target URL, 24-hour interval, and prior check
  were preserved. The same loopback endpoint timed out a request using
  the previous method after the switch. It accepted only an empty POST
  for the POST check and returned 503 for the HEAD check. Returning
  GlitchTip read both checks on all six monitors.

The [monitor fixture](ping-post-conversion.py) reuses the scoped accounts
from the Ping-to-GET fixture. The [replacement runner](replacement.sh)
verifies both directions and the lossless handoff. The focused run used
one PostgreSQL 18.7 container, one origin, and one SDK DSN, with each app
stopped before the other started. Sentry Go 0.50.0 (fixture tree `936c46ee5209eb33c73a9a730a73882c95cdeeea`)
sent `3ce2847ce70943d4a94cbf139618fa80` on GlitchTip and `e36df6ede569451b9f4c6c84b2dbe873` on GoodSentry.
Authenticated project reads verified each event ID, exception, and named
stack frame. The control project returned 404 and returning GlitchTip
read both events.

For [#23](https://github.com/jerolan/good-sentry/issues/23), the
[active HTTP check](active-http-get-evidence.md),
[heartbeat delay and recovery](heartbeat-overdue-evidence.md), and
[status page](status-page-read-evidence.md) have separate replacement
evidence. A remaining end-to-end check is to observe both live monitors
go down and recover on the same published page.
