# Filter project issues by rolling first-seen windows

Pinned GlitchTip v7.0.0 accepted `now` and a single nonnegative minute, hour or day lookback. Ordinary spaces and mixed RFC 3339 and relative dates worked. A synthetic issue crossed the one-minute boundary while a new issue stayed inside it. Hour and day bounds, project isolation, query intersections, invalid operators and units, and short-ID precedence were observed. [Pinned date parser](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L29)

GoodSentry baseline fd14e910eef7bfbb0b306ef3858efa7beed4ff4a returned 422 for the valid relative bounds. Focused candidate sha256:2af7acc3ec97872308a06a9a5f7398ed51d6ba368fa857de9d1a0e068b1fef3b returned the same rolling issue subsets and ingested another ordinary exception. Returning GlitchTip found the original and new issue summaries on the unchanged PostgreSQL container, public URL and SDK DSN.

The tracked replay verifies representative rolling filters on both services. The focused run also measured the one-minute cutoff using the request clock.
