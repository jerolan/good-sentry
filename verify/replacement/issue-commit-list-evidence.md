# Read the first release's ordered commits for an active issue

Pinned GlitchTip v7.0.0 returned the same ordered commits through the bare and organization-scoped routes. A populated later release left the result empty until the first release acquired commits. An active issue without a release returned an empty list. The focused probe checked slug and numeric organization, member session, event tokens, wrong scope and organization isolation. [Pinned issue commit routes](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L207)

GoodSentry baseline 6ccfef4678d3d5097d8f7a2f318ac2f6e9ceedd1 returned 401 to both authorized requests. Focused candidate image sha256:ac898d89ae2653e3d4c0e8dce96d104b21539931288bb3fc0776759ef55e28ae read the original order and optional fields and kept using the first release after another SDK capture. The existing release endpoint replaced its commits. Both issue routes returned the new order and preserved the later release's commits. Returning GlitchTip read the same results and the old and new events from the original PostgreSQL container, URL and SDK DSN.

The implementation shares the existing public release commit serialization. The check covers active issues and normal stored commit documents. Archived and deleted rows are separate flows.
