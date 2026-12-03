# Detect missed heartbeats and recover on a new check-in

A heartbeat monitor records missed checks. Its displayed state changes to
down once the configured consecutive failures are reached. A successful
check-in at the original URL recovers the monitor and starts a new transition
time.

## Reference and replacement evidence

- [Pinned GlitchTip v7](../reference/v7-evidence.md) ran its scheduled worker
  against a local monitor with an eight-second interval and a two-failure
  threshold. The first failed check appeared in the history while the
  monitor remained up. The second changed the displayed state to down. A
  separate monitor received no check-in and recorded its first miss.
- [The public-interface fixture](heartbeat-overdue.py) uses the original
  database and URL for both services. GoodSentry sees the historical down
  state, recovers on a new ping, then records the next two missed checks.
  It also records a miss for a new monitor that never checked in.
  Restored GlitchTip reads those checks and recovers on the original URL.
- [The replacement runner](replacement.sh) uses one writer at a time on the
  same PostgreSQL instance, public origin, and original SDK DSN.

GoodSentry checks heartbeat intervals in the background when uptime is enabled.
It retains the raw missed checks and records the status and hourly totals on
the existing v7 tables. Notification delivery, active probes, and status pages
have separate coverage work under the spec.

The previous GoodSentry revision 7f8c7b3ca8a91682a75fec764ee156267f567164 recorded a recovery ping and never
scheduled the next missed checks. The focused passing image was sha256:c7a02dc0ed141472a7531c2f4a66b619fce5470a549f8ecb000a1a5940309365.
Native public smoke passed.
