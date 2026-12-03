# Manage the visibility and monitor selection of a status page

Authorized staff can edit an existing page at its v7 administration URL.
The form saves the page name, public or members-only visibility, and the
selected monitors. The original page URL remains usable as visibility
changes.

## Reference and replacement evidence

- [Pinned GlitchTip v7](../reference/v7-evidence.md) changed an existing
  page using the normal staff form. The original member-only page used one
  monitor, the form accepted an empty selection, and the published page
  showed two different selected monitors
  under the edited name at the original URL.
- [The public-interface fixture](status-page-settings.py) applies that
  outcome to a second existing page with the GoodSentry staff editor.
  It checks staff access, finds the existing page in the list, and verifies
  the new visibility and the exact monitor selection through the catalog
  and public page. The test verifies empty selection and rejects a missing
  monitor without saving the submitted title or visibility. An ordinary
  organization account has no editor access.
- [The replacement runner](replacement.sh) restores pinned GlitchTip on
  the same PostgreSQL and origin. GlitchTip serves the page configured by
  GoodSentry and uses its staff form to make it members-only again. The
  original SDK DSN also remains in the standard regression.

GoodSentry maintains the page's existing organization and slug. The
staff permission and monitor set are checked as part of the update to
the page and its existing association table.

The previous GoodSentry revision 1a02a1b6c17857a64bc56fc84e1e0d6c175abbbb returned HTTP 404 for the original
staff edit form. The focused replay and native smoke used the same read-only
candidate binary with SHA-256 e78337b3f85c391c7c6e0bda0ad4e73b5d8842d9eca3606fd19970bd86362505. Exact CI runs the normal Docker build.

Two ordinary staff submissions were held at the same disposable page row lock.
Revision `9a9cc26859dcb2892b815683605205db66a8986e` mixed their monitor
selections after release. Taking the page lock before opening the update
statement's read-committed snapshot preserved one complete selection and its
corresponding title after both requests succeeded.

The corrected candidate passed the shared-database replay and native smoke
with local binary SHA-256 1ff408cab56d47e354dccc241a675082475bb190412d2e5d2d7433023336a275. Standard CI runs the normal Docker build.
