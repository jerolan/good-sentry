# List the organizations available to an authenticated account

Pinned GlitchTip v7.0.0 returned the active organizations that belonged to the caller, ordered by name. The response included name, slug, ID, creation date, event intake and throttle settings, status, avatar, early-adopter flag and 2FA flag. A new account received an empty list and zero hits. The reference supported browser sessions and the three organization token scopes. It returned HTTP 401 without either credential and HTTP 403 for a project-only token. The authenticated bearer took precedence over the browser cookie. [Pinned list API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L67)

Baseline GoodSentry 246bdcba returned HTTP 404 for the signed-in account. The candidate reads active memberships from the shared schema, preserves credential precedence and returns the full organization documents with exact date strings. The cursor reuses the established name pagination, and a malformed cursor returns HTTP 422. The pinned list accepts the measured owner, query and sort parameters while returning the same names and order.

The focused replay used one PostgreSQL container and public URL. GoodSentry returned exact documents for two independent members and an empty account, accepted all three organization token scopes, and kept a project-only token from inheriting the browser's access. It followed a cursor from GlitchTip, and GlitchTip followed a cursor from GoodSentry after switching back. Both services walked forward and backward over three distinct names and reported the same totals.

The focused replay passed with candidate sha256:0d7c93b64311584f0dbb94a452bacf258ad10f1f18dcaf6503bfd689b8f4cf83. Go tests, Go vet and independent source review passed. The full CI replacement suite now checks an unauthenticated caller, an empty new account and an existing member against the listed organizations.

Native public functional smoke passed.
