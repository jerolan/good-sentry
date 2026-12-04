# Edit an existing TCP Port monitor

- **Documented.** The pinned organization monitor PUT updates an existing
  monitor. Saving a non-heartbeat monitor queues a check after the update
  commits. [Pinned monitor PUT](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/api.py#L415) · [Pinned monitor save](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/models.py#L107)
- **Reference observed.** On 2026-12-04 UTC, GlitchTip v7.0.0
  (image `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) accepted a fixture owner's change to the
  name and interval of an existing TCP Port monitor. The interval changed
  from four seconds to 86,400 seconds. The same fixture target was
  submitted with the HTTP prefix and read back as 127.0.0.1:18082.
  Both the changed save and an unchanged save recorded a successful new
  check within 0.24 seconds. The read-only token received 403.
- **Candidate verified.** The locally packaged Go 1.27.4 image
  `sha256:53d246b69f8fde6cdf264b7f3f2939c29091c7ad4a534e3d232b31ba789509a2`, built from this increment atop `47eede12609e90cd8709e00ecebec51f87880162`,
  read GlitchTip's monitor and edited a second fixture monitor.
  GoodSentry denied the reader's PUT and preserved the ID, creation time,
  normalized target and prior history. With the worker enabled, the
  changed and unchanged saves produced new checks within 0.92 and 1.11
  seconds respectively. Both occurred well before the saved interval.
  Returning GlitchTip read the settings and both save-triggered checks
  for each monitor alongside its earlier scheduled checks.

The [fixture](tcp-port-monitor.py) exercises only the existing isolated
listener. The edit uses the same validated-destination and opt-in worker
paths as creation and scheduled checks. The replay alternated the apps
on one PostgreSQL 18.7 container, origin and SDK DSN. The Go SDK 0.50.0
fixture (tree `936c46ee5209eb33c73a9a730a73882c95cdeeea`) sent `57c5d3046f56417bbd2f72abfd5ea5ea` on GlitchTip and
`9f9f119e6bc647c28cd67397734e4863` on GoodSentry. Authenticated project reads verified
both event IDs, the synthetic exception and its named stack frame. The
control project returned 404. Returning GlitchTip read both events.
