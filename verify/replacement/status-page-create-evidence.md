# Create a public or members-only status page

A member with project-write permission can create a status page for the
organization. The response contains the name, generated slug, visibility
and empty monitor selection. Members-only is the default. Public pages can
be viewed immediately at the generated URL.

## Reference and replacement evidence

- [Pinned GlitchTip v7](../reference/v7-evidence.md) created pages through
  the ordinary REST collection endpoint. The fixture covers an explicit
  `project:write` token, a signed-in member session, the numeric organization
  alias, denied requests, generated slugs and the public/private views.
- [The public-interface fixture](status-page-create.py) verifies accented
  names, repeated spaces, collision suffixes and the fallback suffix for a
  name without ASCII slug characters. It also verifies the 200-character
  slug boundary and reuse of a slug in another organization. The original
  pages stay readable.
- [The replacement runner](replacement.sh) lets GoodSentry create new pages
  on the same PostgreSQL and public origin. Restored pinned GlitchTip lists
  the new pages and serves their original URLs with the same visibility.
  The standard replacement regression also uses the original SDK DSN.

Page creation inserts into the existing v7 table. Association of monitors
and page configuration controls remain tracked under #23.

The previous GoodSentry revision 9e6a616225d44e71897483a42aacca00c443033b returned HTTP 401 for an authorized
status-page creation request. The focused passing image was sha256:097f2943173b40eb6a0a1fdbb6d97b36ebe0ba679ea66bf8387e6c30400b74d6.
Native public smoke passed.
