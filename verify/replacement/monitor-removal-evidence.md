# Remove an existing uptime monitor

Pinned GlitchTip v7.0.0 and GoodSentry returned an empty 204 for removal
with an authorized project write credential. A repeat request returned 404.
The local replay used a disposable organization with checked Heartbeat and
HTTP GET monitors, a separate organization and a shared status page.

Removal retired the original heartbeat capability and related checks,
cleared the selected monitor's status-page link and kept the other
monitors and organization hourly counts. The reference schema cascades
monitor check history and has a separate status-page relation. GoodSentry
locks the authorized monitor and clears the relation while removing the
monitor in one transaction.

Returning GlitchTip read the retained monitor, its original checks and its
unchanged page and historical count. Both service switches used one
PostgreSQL and one public origin. The monitor removal operation was
exercised in the disposable fixture.

The previous revision 6e6242c19ff213c4dd0bb2743612de90bce0f22d did not serve the authorized monitor DELETE. The
corrected candidate passed focused replacement and native smoke with local
binary SHA-256 5f344181d1a1272bc0322622913b0cf75fc479510f869b64688b1b12b7f840e7. Standard CI runs the normal Docker build.
