# HTTP POST monitor replacement

The public organization REST API configures and edits a POST monitor with an
expected HTTP status and optional response text. The worker sends an empty POST
request. Active HTTP checks run only when the operator sets
`GOODSENTRY_ENABLE_HTTP_UPTIME=true`. The fixture uses a disposable local HTTP
service that accepts an empty POST at both ends of a 307 redirect.

`replacement.sh` runs the same public workflow with pinned GlitchTip v7.0.0 and
GoodSentry on one unchanged PostgreSQL container and public URL. It checks
project-write access, another organization's isolation, the required expected
status, and preserved identity and history after a same-type edit. The local
service returns an unexpected status twice, a matching status with the wrong
body, then a matching status and body. The public checks and change-only
history distinguish the failures, threshold and recovery.

GoodSentry reads the reference monitor before writing its own. GlitchTip then
returns to the same database and reads both edited monitors and their check
history. The wider replay verifies the unchanged original SDK DSN alongside
this monitor-specific check. The proof covers the 307 redirect and ordinary
text. The monitor family still tracks immediate rechecks on edit and retention
of mismatch bodies separately.

The previous revision 5512505ad5ab2e301b83b6cd27692b2cde30dad6 rejected the scoped empty HTTP POST configuration. The
corrected candidate passed focused replacement and native smoke with local
binary SHA-256 0b100f9c9eebe71175dcf5e9e261446839524cfa0834718a3772eb060c0f53a1. Standard CI runs the normal Docker build.
