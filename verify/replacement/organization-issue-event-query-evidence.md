# Open an organization issue by event UUID

Pinned GlitchTip v7.0.0 found the owning issue by SDK and server event UUID. It accepted compact and canonical hyphenated UUIDs, returned a lowercase compact `matchingEventId`, and marked recognized UUID misses with `X-Sentry-Direct-Hit: 1`. Explicit project and environment filters still constrained direct hits. Membership, event scope, both organization identifiers and the unrelated organization control were exercised. [Pinned route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L450)

GoodSentry baseline 3056fdff010d23fbf2a8ac5b046d59857e3921bc returned 422 for the known authorized SDK UUID. Focused candidate sha256:ce7490d7c15a9fd9db6d641e4577f209cac2d5f82c3f12f063c68e17838045eb returned the same original and new issue summaries and exact hit metadata across projects. The returning GlitchTip found the same issues with one unchanged PostgreSQL container, public URL and SDK DSNs.

The tracked replay verifies old and new SDK and server UUIDs, filters and an unrelated organization. Short-ID navigation through the issue list is a separate flow.
