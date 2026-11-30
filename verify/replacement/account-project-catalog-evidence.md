# List an account's projects through REST

GlitchTip v7.0.0 returns the active projects available to the token user from `GET /api/0/projects/`, with a complete organization document and effective membership on each project. It requires `project:read` and sorts projects by name. The local reference probe listed three projects from two organizations and followed both cursor directions. [Pinned route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/projects/api.py)

On November 30, 2026, both services returned the same three documents for an isolated account that owned two disposable organizations. A newly registered account with no organization memberships received an empty list and zero hits. The unrelated reference owner's page contained neither private organization. Project-write, project-admin and organization-read tokens individually received 403.

Both services followed each other's cursors for distinct project names, preserved query parameters and returned exact totals. The replay exercised the existing team and organization catalogues on the same database. Both implementations require a live organization on the account route. The pinned route uses a project manager that filters deleted projects and organizations. The runtime cleanup transition remains unmeasured. [Pinned project manager](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/projects/models.py)

The full replay used one PostgreSQL 18.7 container, public URL and SDK DSN, with one service writer at a time. The candidate image digest was `sha256:29ecd1888e85a22b210e4a3e6d13a0f6966cc6dcf5c9240c93283134d7eb68ad`. Native public smoke passed.
