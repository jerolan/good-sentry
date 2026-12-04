# Recheck an active HTTP monitor after saving

- **Documented.** The interval controls routine checks. In GlitchTip v7.0.0,
  the monitor model also schedules an HTTP check after the saved settings
  commit. [Uptime guide](https://glitchtip.com/documentation/uptime-monitoring/) · [Pinned monitor model](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/models.py#L107)
- **Reference observed.** On 2026-12-04 UTC, GlitchTip v7.0.0
  (image `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`)
  created GET monitor 1 with an interval of 86,400 seconds against a
  disposable loopback responder. The initial check recorded HTTP 200 as up.
  Changing the expected status to 202 recorded a status mismatch within 0.22
  seconds of the PUT. Saving the same configuration again recorded another
  mismatch within 0.21 seconds.
- **Candidate verified.** The locally packaged Go 1.27.4 image
  `sha256:8c30f2100e9a8611e039ad1b5ae66a0fe7638a11637958a510e223e7d869f2b2` built
  from this change atop `b40e45ce4638fcb430cd85f65288dc8407067adb` read
  the three GlitchTip checks. A read-only token received 403 and a token from
  a different organization received 404, leaving settings and history
  intact. With the HTTP worker enabled, GoodSentry restored expected status
  200 and recorded an up check within 0.63 seconds. Saving the same settings
  again recorded another up check within 1.09 seconds. The interval, URL,
  monitor ID, and creation time stayed the same. Returning GlitchTip read
  the saved settings and all five checks.

The focused replay stopped each application before starting the next and kept
one PostgreSQL 18.7 container, the loopback URL, and the original SDK DSN.
Sentry Go 0.50.0 (fixture tree `936c46ee5209eb33c73a9a730a73882c95cdeeea`) sent
`12879163bc1344fa97df742eec383c38` with GlitchTip active and
`07c1e2f1b2954822a9352bddc50cb24e` with GoodSentry active. Both event
IDs, the synthetic exception, and its named stack frame were verified in
the authenticated target project. The control project returned 404 for both
events. Returning GlitchTip read both occurrences.

The opt-in worker keeps pending rechecks in process and coalesces requests
that are waiting for the same monitor. A pending request can be lost on
restart. Completed checks use the shared history and statistics. The
[full replacement runner](replacement.sh) includes the
[monitor fixture](monitor-recheck.py) for CI.
