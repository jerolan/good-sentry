# Edit and delete an issue comment

The canonical organization comment routes in GlitchTip v7.0.0 allow the author, a manager, or an owner to edit or delete a comment. An edit changes the text and preserves the author, ID and creation time. The issue, its status, and its occurrences remain. [Pinned organization comment API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/comments.py)

GoodSentry applies those permissions to the visible controls and to the scoped write. The existing mapped account must be active in the issue's organization. A comment belonging to a different issue or project cannot be changed through the current issue page. Account sessions that only have portal read access cannot submit changes.

The native smoke edited a comment, preserved its timestamp and author, and removed a second comment. It verified the remaining comment and issue state after restart. This change uses the existing native comment schema.

On 2026-11-30 UTC, the [replacement runner](replacement.sh) exercised a member's own comments and a manager's moderation of another author's comments. GoodSentry image `sha256:c5eb09ec5f02b204c28652287777b9a42ede7fa3dae84e255d4d35db93b74678` hid controls from a member for another user's comment, denied direct changes to it, and rejected a comment under the wrong project. The successful edits preserved author, timestamp and ID. The authorized deletions removed only the requested rows.

GlitchTip read back the changed comments and the original issue and event records. Both services used the same PostgreSQL container, public URL and SDK DSN with one service writing at a time. All deletion tests used disposable local data.
