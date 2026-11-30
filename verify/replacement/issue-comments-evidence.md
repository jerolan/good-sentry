# Read and add issue comments

GlitchTip v7.0.0 stores an issue comment with text, a user and a creation timestamp. Its issue comments API lists the newest first. The organization route scopes writes to an issue within the caller's organization. [Pinned comment API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/comments.py) · [Pinned comment model](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/models.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) displayed two GlitchTip comments in GoodSentry image `sha256:02123a497b2f8d7e9124bc9744759dd27d8cc8eed7220bd233695b65a33e8584` in their original order with their IDs, author and creation times. The portal preserved line breaks and displayed markup characters as text. It added a comment under the configured active GlitchTip account. A read-only session and a submission under the wrong project were rejected.

GlitchTip read the new comment with the same author, ID and text. The existing comments, issue status, assigned team and event remained intact. Both services used the same PostgreSQL container, public URL and SDK DSN with one active service writing at a time.

The native smoke persisted a multiline comment with the native Operator author after restart. An upgrade from `ab63ec6` to native schema v17 preserved the existing DSN, issue, event, team and named resolution before adding the new comment.
