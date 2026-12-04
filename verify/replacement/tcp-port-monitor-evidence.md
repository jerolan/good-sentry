# Create, read, and schedule a TCP Port monitor

- **Documented.** The pinned monitor schema accepts a TCP Port target and
  stores a hostname and port. The worker resolves and validates the target
  before opening a connection. [Pinned input schema](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/schema.py) · [Pinned worker](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/uptime/utils.py#L92)
- **Reference observed.** On 2026-12-04 UTC, GlitchTip v7.0.0 (image
  `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) accepted both the bare and HTTP-prefixed spelling of the
  single fixture authority and returned the bare authority on authorized
  reads. The scheduled monitor went up with a response time, recorded
  reason 0 with no response time when the listener was stopped, and
  recovered after it restarted. The create endpoint returned 403 to the
  read-only token and 404 to a token from another organization.
- **Candidate verified.** The locally packaged Go 1.27.4 image
  `sha256:e54ff3b4bc7157febb031f86c8795675ec701e0482d4e12b64aaacadd1e219ac`, built from this increment atop `d968f96849ecd00a831fe1a0b8d28f376e58fb4e`, read the
  reference configuration and history and created its own monitor with
  the same normalized target and scope checks. Its scheduled worker
  recorded the same up, refused and recovered states. Returning GlitchTip
  read both configurations and their original check histories.

The [monitor fixture](tcp-port-monitor.py) used only the existing isolated
listener at 127.0.0.1:18082. It stopped and restarted that listener to
observe an ordinary refusal and recovery. GoodSentry's TCP worker uses the
existing opt-in, destination eligibility, resolved-address validation and
exact local fixture authority. The check closes the connection without
sending application data. The existing allowlists and production
configuration are unchanged. This increment covers creation, reads and
scheduled checks. [TCP Port edits](tcp-port-edit-evidence.md) have their own replay evidence.

The focused [replacement replay](replacement.sh) used one PostgreSQL 18.7
container, public origin and SDK DSN. Each app stopped before the other
started. Sentry Go 0.50.0 (fixture tree `936c46ee5209eb33c73a9a730a73882c95cdeeea`) sent
`7e1c30b418ba4abba7b26e3230fa07bf` on GlitchTip and `82ed0d286c584b7e97230e28c662cfd7` on GoodSentry.
Authenticated reads verified both event IDs, exception and named stack
frame. The control project returned 404 and returning GlitchTip read both
events.
