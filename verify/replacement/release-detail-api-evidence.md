# Read a release with an existing API token

GlitchTip v7.0.0 exposes release details at `GET /api/0/organizations/{organization}/releases/{version}/` and `GET /api/0/projects/{organization}/{project}/releases/{version}/`. The organization can be a slug or canonical numeric ID. The bearer token must grant `project:releases`, belong to an active account, and reach the live organization through a membership. The project route also requires a project association. [Pinned release routes](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/api.py) · [Pinned permissions](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/api/permissions.py)

Both routes are available in GoodSentry's shared storage mode. The token is checked against the same PostgreSQL data as the release, with the credential, scope, membership, and release all read in one statement. GoodSentry omits soft-deleted projects from these responses and their project routes.

The earlier repository association observation remains open. The pinned GlitchTip release detail fails to serialize a linked repository. The release fixture for this REST proof uses an unlinked repository field. [Repository evidence](release-repository-evidence.md)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) issued the same GET requests and used the original bearer token in GlitchTip, GoodSentry image `sha256:e04bfb609e3608d165389019a9a8f8a23a5ae0aeb70bdf524103d546e25115c9`, and GlitchTip again. Both scopes and both organization spellings returned the same version, project associations, opaque data, dates and counters. GlitchTip read back the metadata edited through the GoodSentry portal. The PostgreSQL container, public URL, and SDK DSN were unchanged, with one active writer at a time.

Missing or revoked credentials returned HTTP 401, a valid token without the release scope returned 403, and an organization outside the token account's membership or a project without the release returned 404. The release token could not sign into the GoodSentry operator portal.
