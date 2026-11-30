# List a team's projects through REST

GlitchTip v7.0.0 returns base project documents from `GET /api/0/teams/{organization}/{team}/projects/`, sorted by name and including the actor's effective project membership. It requires `project:read`. Tokens with only `team:read`, `project:write` or `project:admin` each received 403. A missing team or organization returned an empty catalogue with zero hits. [Pinned route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/projects/api.py)

On November 30, 2026, both services returned the same three complete project documents, names, IDs and counts. An ordinary member saw effective membership for a project through another team to which the project was linked. The replay used both numeric and slug organization routes and the same team slug in a separate organization. An authorized owner saw that organization's distinct project. The ordinary member saw an empty catalogue there. A team linked only to a soft-deleted project returned an empty project catalogue.

Both services followed forward and reverse pages across the switch, preserved the query parameters and reported exact `X-Hits` and `X-Max-Hits`. The exchanged cursors used distinct project names. Cursor exchange inside groups of identical project names remains unmeasured. The full replay also exercised the existing timestamp-based release, key and project-team catalogues.

The full replay used the same PostgreSQL 18.7 container, public URL and SDK DSN, with one writer at a time. The candidate image digest was `sha256:f0f99108ae0b6518350b10e80bf5358abc55b64783c57297b4504a8cab41a021`. Native public smoke passed.
