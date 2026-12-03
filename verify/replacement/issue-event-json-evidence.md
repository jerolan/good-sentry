# Export raw JSON for a stored issue error

Pinned GlitchTip v7.0.0 returned the same raw document by SDK event ID or server UUIDv7, in compact or hyphenated form and through slug or numeric organization. It returned stored exception and request data, UTC datetime, epoch timestamp with fractional seconds, level, event type, project, transaction, tags and hashes. Absent optional fields were omitted. An ordinary member session and the three event scopes reached the same payload. The fixture verified 401 without authentication, 403 without event scope, 404 for outside organization or another issue, and 422 for a malformed UUID. [Pinned raw JSON route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/events.py#L403)

GoodSentry baseline 6b1b73b1fcef8586cef4546bea2e12b4c348621f returned 401 for the authorized export. Focused candidate sha256:6c7edb4344d25d04060fe61d2aa82a5357defe4e489784e05f33f4b12f22bd1c returned the same pinned stored document and exported a new capture on the existing SDK DSN. Returning GlitchTip matched both exports through both IDs. The fixture used one unchanged PostgreSQL container and public URL. Go checks and independent review passed.

This evidence covers an ordinary error stored in live PostgreSQL. Archived reads and additional payload shapes remain separate.
