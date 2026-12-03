# Create an HTTP GET monitor

The pinned GlitchTip and GoodSentry collection accepted a valid HTTP GET
monitor configuration through the normal organization POST. The paired
replay checked write scope, foreign organization denial, required fields,
same-organization project association and foreign project isolation. A GET
monitor has a null heartbeat endpoint and keeps the configured HTTP URL.

The reference created an older monitor and checked it through a disposable
loopback responder. GoodSentry used the same PostgreSQL and public origin,
created a new monitor from an authenticated session and recorded a healthy
check through its explicitly enabled worker. Returning GlitchTip read both
configurations and both recorded checks. The integrated replay repeats the
existing heartbeat create assertions at the same API.

GoodSentry validates the authorized target before persisting the monitor.
The active worker validates the destination again when it opens a connection.
The local-only target and the existing HTTP worker opt-in were confined to
the replay. The existing Railway environment remains on its configured settings.

The previous revision 6e941d4a227dccf8233da51b2f517ec03fae3a95 rejected the authorized GET configuration.
The corrected candidate passed the focused replay and native smoke with
local binary SHA-256 3adb3483b554990efc26d4f239f96f110c3f7951fef7e9aba7fe460e70a90fa9. Standard CI runs the normal Docker build.
