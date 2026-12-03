# Filter project issues by tag presence

Pinned GlitchTip v7.0.0 selected one issue by its exact tag key even when two different values supplied a match. The issue's three events still counted, including an occurrence in an environment that did not carry the key. The project list accepted optional quotes and intersected tag presence with severity, status, following words, numeric issue IDs and environment. The wrong project, unknown keys and uppercase forms received no results. [Pinned predicate](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L189)

GoodSentry baseline c9a870b6248bf52c3985a0a704d4816e2d432183 returned 422 for the known tag key. Focused candidate sha256:c76482ee4d93691b0422a732d9b5e455279440d965d39f63365dba1d8d409b82 returned the same unique summary and whole-issue counts. Both services found the new tagged occurrence's issue on the unchanged PostgreSQL container, public URL and SDK DSN after the replacement.

The tracked replay verifies previous and new issue IDs and counts, including the environment whose own event does not have the key. Tag-value predicates and repeated structured keys have separate criteria.
