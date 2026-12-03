# Resolve an issue by short ID through its organization API

GlitchTip v7.0.0 returned its complete short-ID wrapper for an active issue. Slug and numeric organization routes returned the canonical organization slug. Lowercase and surrounding spaces normalized to the display ID. A member browser session and all three event scopes worked. Anonymous requests returned 401, the wrong scope returned 403, and unknown or out-of-scope records and malformed or out-of-range IDs returned 404. [Pinned route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L394)

GoodSentry baseline 74f48a03734b5ee3b6b1a781035bb1332dab252f returned 401 at the same path with a valid event bearer and known issue. Focused candidate sha256:9a897eb83c4150b1b08f5aa0afc6c88ec7f2f1e12a1e6b02a3a21476242811af returned the five-field wrapper and a complete issue summary equal to the pinned response. A new ordinary SDK event produced a new issue and display ID. GlitchTip returned the same wrappers on the unchanged PostgreSQL container, public URL and SDK DSN after the service swap.

The tracked replacement suite checks the old and new complete wrappers and an unrelated organization miss. The focused rotation also covers numeric routing, authorization, case and whitespace, and input bounds.
