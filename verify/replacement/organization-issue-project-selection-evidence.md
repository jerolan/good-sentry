# Select projects in the organization issue list

Pinned GlitchTip v7.0.0 treated repeated `project` IDs as a scoped union. Duplicate projects yielded one summary per issue, unknown and signed non-matching IDs returned no records, and malformed or empty values returned 422. The reference did not include issues from a live control project in another organization. Both aliases and both cursor directions retained the selected project set. [Pinned project predicate](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L59)

GoodSentry baseline ff13f3319bbd7955a344ba6e1865a1e8f4d98b4e returned 422 for a valid project selection. Focused candidate sha256:b779b64fe9fb3b7ebdb02272344d147efa0025b57ce5c41063a93bc06629d9f8 read the same summaries and scoped links. A new event in one selected project was visible through its own selection and the union. Returning GlitchTip read the same results and cursors on the unchanged PostgreSQL container, public URL and original SDK DSNs.

The tracked replay verifies representative selected and excluded projects, page totals and malformed input.
