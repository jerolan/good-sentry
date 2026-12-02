# Read a stored issue event by identifier

Pinned GlitchTip v7.0.0 returned the same document by compact or hyphenated SDK event ID and server UUIDv7. It accepted both the bare and organization routes, including a numeric organization. Previous and next IDs came from the same issue. An ordinary member session and event token scopes accessed the event and its server-ID report. The fixture confirmed HTTP 404 for another issue's event and 422 for a malformed UUID. [Pinned issue detail routes](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/events.py#L276)

GoodSentry baseline d96bc476fb6e21b20820775ad50ebce024f13587 returned 401 to the authorized routes. Focused candidate sha256:689253f36a3ad6bdddde46249a445e4ebbc63f10f8c4e4d252fa40229ffd4f32 returned both original documents and a new capture on the original SDK DSN. Returning GlitchTip matched all three documents, the updated neighbor, and the original report by both identifiers. Both applications used the same PostgreSQL container, public URL and SDK DSN. Go checks and independent review passed.

This fixture covers ordinary stored errors in live PostgreSQL. Archive lookup, cleanup transitions and additional payload shapes remain separate.
