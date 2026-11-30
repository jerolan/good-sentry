# List an organization's projects through REST

GlitchTip v7.0.0 returns active project documents and team IDs and slugs from `GET /api/0/organizations/{organization}/projects/`. It requires `project:read` and sorts projects by name. The route applies each `team:` inclusion and `!team:` exclusion cumulatively. It ignores unrecognized query terms. It preserves the filters in pagination links and returns the complete team list for each selected project. [Pinned route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/projects/api.py)

On November 30, 2026, both services returned identical records and team links. They agreed on intersection, exclusion, repeated clauses, unknown terms, opposing clauses and an empty team name. The numeric organization route returned the same projects to a regular member with the actor's effective membership. A project in an unrelated organization was visible to its owner and omitted for the member. Deleted projects were omitted. Team-read, project-write and project-admin tokens individually received 403.

The candidate followed a reference cursor with its filter intact, and the reference followed the candidate's cursor after the switch back. The replay checked both directions and exact hit counts. The cursor exchange used distinct project names. The shared pagination and team scoped catalogue also passed the full regression.

The replay used one PostgreSQL 18.7 container, public URL and SDK DSN, with one service writer at a time. The candidate image digest was `sha256:d7217ff8d0a39dd8a1883220dc701af0df2e6de27147e5de5dd5654e94318dbe`. Native public smoke passed.
