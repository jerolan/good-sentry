# List the organization's status pages and selected monitors

A member or an explicit `org:read` token can list the organization's
public and members-only status pages through REST. Page entries include
the selected monitors and their recent check history. Pagination returns
a count and compatible continuation links.

## Reference and replacement evidence

- [Pinned GlitchTip v7](../reference/v7-evidence.md) listed three pages
  with both visibility values, processed forward and reverse cursors, and
  returned the latest 60 of 61 checks for one selected monitor and an empty history for the waiting monitor.
  A different organization account sees an empty list, and an incorrect
  token scope receives HTTP 403.
- [The public-interface fixture](status-page-catalog.py) reads the same
  catalog through GoodSentry, continues a reference-generated cursor, then
  observes a new page and heartbeat check. It compares the selected
  monitors by ID and preserves the reference's check-history order.
  Restored GlitchTip continues
  the GoodSentry-generated cursor and reads the new records.
- [The replacement runner](replacement.sh) uses one writer at a time
  with the original PostgreSQL, public origin and SDK DSN. Access to the
  public HTML view remains governed by each page's configured visibility.

GoodSentry reads scoped catalog and monitor data in a single database
snapshot and limits the checks per monitor. Editing visibility and
associating monitors remain tracked under #23.

The previous GoodSentry revision 6f6b60ed5176b73dcf81a16117d2752112e2d8c3 returned HTTP 401 for an authorized
catalog request. The focused replay and native smoke used the same read-only
candidate binary with SHA-256 393c180671fa11bb5a81c3fc89965db709d18a25d109765a6a231854fcbb0585. Exact CI runs the normal Docker build.
