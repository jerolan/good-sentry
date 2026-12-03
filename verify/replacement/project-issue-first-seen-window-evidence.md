# Filter project issues by absolute first-seen dates

Pinned GlitchTip v7.0.0 applied inclusive `start` and `end` bounds to the issue's stored first-seen time. Equivalent UTC and offset timestamps matched. Open and reversed ranges, invalid input, project scope, ordinary filter combinations, direct SDK event hits and short-ID precedence were observed. The equality check located the exact microsecond through the public list since the displayed issue timestamp has millisecond precision. [Pinned filters](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L59)

GoodSentry baseline b047180efcf460acb8db5735a96af405ffc80743 returned 422 for the valid bounded query. Focused candidate sha256:b67c03414174c5e614ba135b6dde47959802761a0c1e7f183c5424c07b8746b9 returned the same old issue ranges, found a new issue and recorded a recurrence. The old issue kept its original first-seen interval. Returning GlitchTip returned the same results with one unchanged PostgreSQL container, public URL and SDK DSN.

The tracked replay exercises representative original and new issue windows, empty reversed bounds and project scope. Relative date expressions have separate acceptance criteria.
