# Filter a project issue list by explicit issue IDs over REST

Pinned GlitchTip v7.0.0 selected repeated IDs only inside the requested project. Duplicated and foreign IDs did not add rows. An invalid or empty supplied ID returned 422. Valid selections preserved the status intersection, sort and cursor links. [Pinned ID filter](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L59)

GoodSentry baseline 5e874e25e3deed6c7f1657be374095a484847a5f returned 422 to the authorized filter. Focused candidate sha256:3a16b01384a390dbd5fa2b90de0b2aae60b9c3cbb78e1c49baf6bf44ebc8cb78 returned the same summaries, permitted missing matches to produce an empty list and followed both pinned cursor directions. A new capture reordered an issue within the same selection. Returning GlitchTip read the same two issues and both captures through the original DSN and followed both candidate links on the unchanged PostgreSQL container and public URL.

The list reuses the existing explicit ID parser and applies those IDs inside the scoped page and count. It validates the raw query before accepting a selection. This proof uses ordinary integer IDs and distinct occurrence timestamps.
