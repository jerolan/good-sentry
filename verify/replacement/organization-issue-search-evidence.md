# Search an organization's issues by words and structured predicates

Pinned GlitchTip v7.0.0 combined basic status, severity, exact tag values, tag presence, words and title wildcards across projects in an authorized organization. Exact quoted tag values retained their internal spaces. The list combined search with environment and project selections, kept whole-issue summaries and totals, and preserved the query through both cursor directions. [Pinned organization route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L431)

GoodSentry baseline 48297b37c0bf5bdb06147695b6e8fca33460cd66 returned 422 for an ordinary status search. Focused candidate sha256:fee74c225e0fd70a23dcdaab82c0be007c47761289923d5a83cfc401a991e960 returned the same earlier summaries and filtered cursor results, and a new capture became visible in the second project. Returning GlitchTip found the same new summary and cursor pages using the unchanged PostgreSQL container, public URL and SDK DSNs.

The tracked replay exercises representative words, wildcards, structured predicates, organization and project scope, and page directions. Direct UUID and short-ID navigation and repeated structured keys have separate criteria.
