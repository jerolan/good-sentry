# Convert an existing Ping monitor to HTTP GET

- **Documented.** GlitchTip Ping uses HEAD. GET checks the expected HTTP
  response. The pinned organization monitor PUT saves a monitor by its
  existing ID. [Uptime guide](https://glitchtip.com/documentation/uptime-monitoring/) · [Pinned uptime API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/api.py#L415)
- **Reference observed.** On 2026-12-04 UTC, pinned GlitchTip v7.0.0 (image
  `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) returned 200 for the authorized PUT converting monitor
  1 to GET. It retained the ID, creation time, target URL, 24-hour interval,
  and successful HEAD check at 15:39:15.492Z. The fixture returned 503 to HEAD
  and 200 with matching text to GET on the same target. GlitchTip recorded
  the successful GET check at 15:39:15.926Z.
- **Candidate verified.** The locally packaged Go 1.27.4 image `sha256:f198c9defa548580ebcd0647e5d864955cda6f3aa25271faab2e4054922e048c`
  built from this change atop `b496f45c307a855722a043a94fd52e56f428594f` read that converted monitor and a
  second Ping monitor created by GlitchTip. GoodSentry converted the second
  monitor through its existing PUT with the HTTP worker enabled. Monitor 2
  retained its ID, creation time, URL, interval, and HEAD check from
  15:39:16.238Z, then recorded a successful GET at 15:39:23.285Z.
  Both services returned 403 to the read-only token and 404 to the token
  from another organization, with the original settings and history intact.
  Returning GlitchTip read both conversions and both checks for each.

The focused replay used one PostgreSQL 18.7 container, one loopback origin,
and the original SDK DSN, stopping each app before the next app started.
Sentry Go 0.50.0 (fixture tree `936c46ee5209eb33c73a9a730a73882c95cdeeea`) sent
`4ef39eb7d2014d85858e95de23434ee5` on GlitchTip and `db5579dbf59a4530a01c2466e2a692c9` on GoodSentry.
The authenticated project API verified each event ID, exception and named
stack frame. The control project returned 404. Returning GlitchTip read
both events. The [full replacement runner](replacement.sh) exercises the
same [monitor fixture](ping-to-get.py).

This evidence covers the Ping-to-GET direction.
