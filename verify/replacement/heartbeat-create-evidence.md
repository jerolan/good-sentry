# Create a heartbeat monitor through REST

Organization members with a qualifying role can create a self-hosted
heartbeat monitor through the v7 collection endpoint. Clients can use
an existing account session or an explicit `project:write` token. The
response supplies a fresh check-in URL and an empty history. The monitor
may reference a project and environment in the same organization.

## Reference and replacement evidence

- [Pinned GlitchTip v7](../reference/v7-evidence.md) creates a pair of
  heartbeat monitors via public API. One is associated with a project and
  an environment created by the Go SDK. A second request uses a session
  and Python field names, passes identifiers from another organization,
  and produces an unassociated monitor. The check also covers a default
  confirmation threshold and omitted URL.
  Both monitors use a one-day interval so the reference's overdue scheduler
  stays outside the creation replay.
- [The public-interface fixture](heartbeat-create.py) verifies separate
  authorization, membership, interval, timeout and confirmation checks.
  The configured monitor has no history until a check-in arrives.
- [The replacement runner](replacement.sh) lets GoodSentry read both
  reference-created monitors and create equivalent records. Restored
  GlitchTip reads the new records and accepts the first local check-in
  at each URL GoodSentry issued. PostgreSQL and the public origin stay
  unchanged. The standard replacement suite also reuses the original SDK DSN.

GoodSentry creates records in the existing v7 monitor table. This change
requires no uptime schema migration. The check-in handler, scheduling,
monitor administration beyond creation, and status pages remain under #23.

The previous GoodSentry revision 74ffd80a16a567e5d0dd811882800347263b7334 returned HTTP 401 for
an authorized heartbeat creation request. The focused passing GoodSentry image
was sha256:cd481f57e99f18a367522f43ed0db876a595f2575b14118f20aa961d011d48ff. Native public smoke passed.
