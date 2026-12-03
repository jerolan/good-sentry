# Filter project issues by an exact tag value

Pinned GlitchTip v7.0.0 returned the scoped issue for an equal tag key and value. A simple unquoted operand and both quote forms worked. Quoted matches preserved consecutive internal spaces and a literal ampersand. A similarly named issue with a one-space value returned separately. The issue count remained the whole count under combined tag presence, severity, status, text, environment and numeric issue filters. [Pinned predicate](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L195)

GoodSentry baseline 04c0dae1d44119c2ae418e78e6ca624dfba4cd34 returned 422 for the exact tag expression. Focused candidate sha256:a791aaa8ad8a45f2996e6b01410bea41f64a8f248a77d4b1fcb2b927430623f2 returned the same old summaries and captured a new tagged event. The original PostgreSQL container, URL and SDK DSN stayed in place. Returning GlitchTip selected the same old and new issues with the exact quoted values.

The tracked replay verifies literal-space distinctions, complete counts and scope with a representative set of query combinations. Repeated tag-value predicates and other quoted query grammar have separate acceptance criteria.
