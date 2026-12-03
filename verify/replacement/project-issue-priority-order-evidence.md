# Sort project issues by priority

Pinned GlitchTip v7.0.0 ranked project issues by a combination of occurrence count and recency. Two issues with one occurrence each followed their last-seen order. Full ascending and descending rankings were observed with scoped filters. The pinned public service sometimes repeated the first issue when following its own first next cursor, even when all scores differed. The repeat occurred in both sort directions across two fixture runs. [Pinned calculation](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L223)

GoodSentry baseline bc32c6c0730ed84875ff819a8d428baf45a7ae21 returned 422 for this sort. Focused candidate sha256:68a0efcb1a4a13a2e32e6e1561df6f56b4c337ed1dd483d4078eba9af7486cdc returned the expected ordering, followed the tested starting links issued by the reference, and advanced its own pages in both directions. An ordinary SDK recurrence moved the same issue to the top. Returning GlitchTip showed the same full ranking over the unchanged PostgreSQL container, public URL and SDK DSN.

The tracked replay checks the candidate's page progression and the returning reference's complete order. The evidence records the pinned cursor repeat separately. Equal priority scores have separate acceptance criteria.
