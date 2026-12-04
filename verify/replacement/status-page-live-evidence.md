# Publish live HTTP and heartbeat downtime and recovery

- **Documented.** GlitchTip probes HTTP services and receives heartbeat
  check-ins. The pinned public status page renders selected components and
  their last-change information with a 60-second server-side cache.
  [Uptime guide](https://glitchtip.com/documentation/uptime-monitoring/) · [Pinned page view](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/views.py) · [Pinned template](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/templates/uptime/statuspage_detail.html)
- **Reference observed.** On 2026-12-04 UTC, GlitchTip v7.0.0
  (image `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) recorded a real HTTP 503 and a missed heartbeat.
  The single published URL showed both component rows as “Down since”.
  Restoring HTTP 200 showed “Service is working normally” for HTTP while
  the heartbeat remained down. Resuming check-ins on its original URL
  restored both rows to normal. The replay waited for the public cache
  to expire. The combined status is conveyed by the two component rows.
- **Candidate verified.** The locally packaged Go 1.27.4 image `sha256:5a68ace01839cc78fe6d13f641365a85a26338c4ad219c45355acfdcc52b54f5`
  built from `8f58588467116c56b351fb62f1d3e823a4dff45b` displayed the same sequence on the existing page.
  That build needed no application change. Its down rows exposed the exact
  check transition times as HTML time elements and the corresponding
  visible UTC minutes. Both applications served the published page to an
  anonymous reader and a signed-in outsider. The unpublished control page
  was served to a member and returned 404 to other readers. The public
  HTML excluded the unpublished title, slug and component, the HTTP
  target URL and the heartbeat check-in capability.

The [live fixture](status-page-live.py) uses existing test accounts and
one published page. Authorized saves prompt real HTTP probes against the
controlled endpoint. The heartbeat misses a normal eight-second interval
during each phase and is recovered by a normal check-in. A longer
heartbeat interval between phases preserves the observed history while
the broader suite runs. The fixture polls the visible states without
changing GlitchTip's cache. The CI timeout allows for two cache expiries.

The focused replay alternated the two applications on one PostgreSQL 18.7
container, origin and SDK DSN. Returning GlitchTip served the original
published page and read the check history produced by both apps.
The Sentry Go 0.50.0 fixture (tree `936c46ee5209eb33c73a9a730a73882c95cdeeea`) sent `3a1b7675a01b4df499b6870b24c6a602` on
GlitchTip and `468f5c4034604ac48d17a1bf85f16302` on GoodSentry. Authenticated project reads
confirmed both event IDs, exception and named stack frame. The control
project returned 404, and returning GlitchTip read both events.

This is the integrated local evidence for [#23](https://github.com/jerolan/good-sentry/issues/23).
Railway verification uses read-only public health probes.
