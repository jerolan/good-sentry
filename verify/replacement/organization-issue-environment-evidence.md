# Filter organization issues by environment

Pinned GlitchTip v7.0.0 returned the union of repeated exact environment filters across authorized projects. An issue seen in two environments appeared once and kept its complete occurrence count. The reference preserved the filter while paging and combined it with explicit project IDs. Unknown, empty and case-mismatched values returned no matches. [Pinned filters](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L59)

GoodSentry baseline 6da9a663e8f2ed96e461e4374e195e4c35275793 returned 422 to the valid environment parameter. Focused candidate sha256:af269b3f370eb0e774a6d676908eb5a708199719186169f9a2e448d61b166c0e reproduced the earlier summaries and scoped cursor links. A new event in a selected environment updated the appropriate organization selection. Returning GlitchTip continued the same pages with one unchanged PostgreSQL container, public URL and the original SDK DSNs.

The tracked replay exercises exact environments, repeated selection, project intersection and pagination. Distinct-timestamp cross-service cursor exchange and whole-issue counts across multiple environments were measured in the focused rotation.
