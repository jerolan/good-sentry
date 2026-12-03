# Filter organization issues by first-seen dates

Pinned GlitchTip v7.0.0 used inclusive absolute first-seen bounds across projects. The fixture checked equality at the stored microsecond, equivalent UTC and offset forms, and the rolling one-minute cutoff. Absolute and relative bounds combined with project, environment and ordinary search. The bounds constrained event UUID results, while a found opted-in short ID retained its direct navigation precedence. [Pinned first-seen filters](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L29)

GoodSentry baseline 114cf435971b2c6ac4fae48cf912bc87fd425e74 returned 422 for the valid date window. Focused candidate sha256:ffdb4104b160619ba4d93a9daf866f8641c30f83b68df98b34a04d0355d1db4b returned the same scoped ranges and exchanged tested cursors. After a recurrence, the old issue kept its original first-seen boundary. The returning reference read the same old and new issue summaries on one unchanged PostgreSQL container, public URL and SDK DSNs.

The tracked replay checks representative absolute, relative, mixed, reversed and invalid ranges. The focused rotation covers exact microsecond inclusion and cross-service cursor exchange.
