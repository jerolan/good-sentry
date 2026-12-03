# Filter a project's active issue list by one status over REST

Pinned GlitchTip v7.0.0 returned scoped issues matching unresolved, resolved or ignored. It accepted quoted values and surrounding whitespace, and an empty query returned the unfiltered list. The filter affected both totals and pagination. A different project and an unrelated account retained their own access and results. [Pinned status query parsing](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L175)

GoodSentry baseline 5d13f6274829015879f63112c92b3bb03abb37c9 returned 422 to the authorized query. Focused image sha256:b8232d2d0f7e5482ce7a13254fd8c1a6cd6645ea7aaf9c521f695be9e38fa8ca returned the same issue summaries and totals and accepted both reference cursor directions. A new occurrence on the original SDK DSN reopened its issue, moving it out of the resolved group and into the unresolved list. Returning GlitchTip read the same filtered results and continued both candidate cursor directions on the unchanged PostgreSQL container and public URL.

The same status predicate applies before both page selection and count. The proof covers one status term at a time, an empty query and distinct occurrence timestamps. Combined filters and alternate orders remain separate.
