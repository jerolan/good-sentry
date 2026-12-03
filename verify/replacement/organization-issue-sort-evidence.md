# Sort organization issues by time, count and priority

Pinned GlitchTip v7.0.0 returned both first-seen, last-seen, count and priority orders across selected projects. Distinct time and count positions continued in both cursor directions. The reference returned the expected complete priority rankings, but a descending priority next cursor repeated the first issue in the focused probe. [Pinned sorts](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L68)

GoodSentry baseline 9758a76cf2317e9ff12f8a92fc3ba1e4538ad047 returned 422 for first-seen ordering. Focused candidate sha256:8e627bcfe95da44cc2d5d1fb0fc2d4215ec246160e9807ac846a9509499c93fc returned the expected scoped ranks, paged all eight orders, and exchanged the tested date and count links. New SDK occurrences changed count, recency and priority while keeping the original first-seen dates. Returning GlitchTip showed the same rankings and could continue the tested time and count cursors on one unchanged PostgreSQL container, public URL and SDK DSNs.

The tracked replay uses reranked project fixtures through the organization endpoint. It verifies candidate pages for all orders and returning reference time and count pages and full priority ranks. Tied sort positions and unrestricted priority cursor exchange have separate criteria.
