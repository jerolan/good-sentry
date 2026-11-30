# Register releases with an existing API token

GlitchTip v7.0.0 accepts POST at `/api/0/organizations/{organization}/releases/` and `/api/0/projects/{organization}/{project}/releases/`. A project request links the named project. An organization request links the valid projects from that organization and rejects a list with no valid project. A repeat returns the existing release and can add project links while preserving the original metadata. [Pinned release API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/api.py)

GoodSentry enables these routes in shared storage. It checks the existing bearer and carries out the release insert, project associations, and response read in one transaction. The release and association uniqueness constraints prevent duplicate records. Both the SDK and portal registration paths use the same release and association operations.

On 2026-11-30 UTC, the [replacement runner](replacement.sh) used the same bearer token to register through both routes in GlitchTip and GoodSentry image `sha256:6b62d17fbd7c2a7823ac7c62d7d2ea0490dca46ab84aa0581f20be458a18cbeb`. Both systems preserved the original release date and source reference when a retry added a second project. An out-of-organization slug was ignored alongside valid projects. Requests with no valid project or a null project entry were rejected without creating a release.

Two concurrent project registrations of a new version converged on one set of metadata and two project links in each service. On return, GlitchTip read both GoodSentry releases across the original projects and resolved the SDK event to the release created in GoodSentry. The PostgreSQL container, public URL and DSN were unchanged. Only one service wrote at a time.

Authorization fixtures checked a revoked token, insufficient scope, and an unrelated organization membership. GoodSentry returns HTTP 401 for a missing or revoked bearer on these routes. The status and body differences for GlitchTip's session fallback are outside the bearer registration proof.
