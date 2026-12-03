# Open existing public and members-only status pages

A visitor can open an existing public status page at its original
organization and page URL. A members-only page is available to a signed-in
member of that organization. The page shows each selected monitor, its
current state, and when a down state began. Check history is available
through the authenticated monitor interface.

## Reference and replacement evidence

- [Pinned GlitchTip v7](../reference/v7-evidence.md) rendered public
  and members-only pages configured through the ordinary local admin form.
  The public page displayed healthy, down, and waiting states. The private
  page displayed its selected monitor for a member. Anonymous and
  out-of-organization requests for the private page received HTTP 404.
- [The public-interface fixture](status-page-read.py) verifies the same
  URLs, monitor selection, state and access in GoodSentry and after
  switching back to GlitchTip. The rendered views contain no heartbeat
  check-in capability. Page reads check the organization and selected
  monitor association.
- [The replacement runner](replacement.sh) uses one PostgreSQL instance
  and origin with one writer at a time. The standard replacement regression
  verifies the original SDK DSN.

GoodSentry reads the existing page and monitor records without changing
their configuration. Page creation, management and status selection are
separate proof slices.

The previous GoodSentry revision 7726509ee8fe2811528788f0070be1dc30a6ae9e could not serve the existing public
status page. The focused passing image was sha256:449eef0d111b4f786482d3993b4aec653c787e48109eeb8822e4e2fef0af10e5. Chromium rendered the
three public states at 360 px without horizontal overflow. Native public
smoke passed.
