# Existing HTTP GET uptime operation

Pinned GlitchTip v7.0.0 and GoodSentry used a disposable HTTP responder on
loopback inside each running application's network namespace. The existing
monitor kept its configuration, numeric ID, target URL and API URL across
switches on the same PostgreSQL. The worker resumed from the shared history.

Both worker attempts followed a same-origin redirect, matched the configured
status and body, recorded raw wrong-status checks before the second failure
confirmed downtime, distinguished body mismatch and timeout, and recovered
on the next successful check. Status and body results retained response
times. A timeout retained its failure reason and a null response time.
The dedicated checks API returned both change filters and the hourly count
matched the stored check rows. Returning GlitchTip read GoodSentry's checks
and recovered monitor state.

For a self-hosted instance using the GlitchTip v7 database layout, set
`GOODSENTRY_ENABLE_HTTP_UPTIME=true` to run existing HTTP GET monitors.
The existing `GLITCHTIP_ENABLE_UPTIME` switch also needs to be enabled.
The new HTTP worker defaults off so a source release leaves pilot probe
activity as configured. The local proof used an explicitly selected
loopback origin on a disposable instance. Public runtime destinations
use bounded DNS, connection, redirect, timeout and body handling.

Existing GET monitors with valid configuration are covered here. Monitor
administration, other active monitor types, delivery and body mismatch
diagnostic payloads have separate acceptance work.

The previous revision f08bbe34c353eaaad0fbd755a97dcac7a50a5fa6 read stored history without scheduling GET checks.
The corrected candidate passed the focused replay and native smoke with
local binary SHA-256 3604f160b0bc39ce8c9d59d112639b294e091001d2998e0c65081f92805b9b77. Standard CI runs the normal Docker build.
