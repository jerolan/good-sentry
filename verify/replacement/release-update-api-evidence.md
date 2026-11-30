# Edit release metadata with an existing API token

GlitchTip v7.0.0 accepts PUT on the organization and project release detail routes. The token must grant `project:releases` through an active member of the organization. The operation updates the source reference and release date. Explicit JSON `null` clears either field. Omitting the date uses the current time. [Pinned release API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/api.py) · [Pinned schema](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/schema.py)

The pinned reference accepted timestamps with a UTC offset, date-only values, local timestamps in the reference's default UTC timezone, and Unix seconds or milliseconds. GoodSentry accepts those forms in shared storage, with an 8 KiB request limit for this two-field update. The token, membership, and release scope are checked in the statement that performs the update. [Pydantic datetime types](https://pydantic.dev/docs/validation/latest/api/pydantic/standard_library_types/#datetimes)

In the replacement fixture, GlitchTip returned HTTP 403 for a missing or revoked bearer on PUT. GoodSentry's bearer-only route returned HTTP 401 for those cases. The original `GET` detail routes continued to return HTTP 401 on both systems.

On 2026-11-30 UTC, the [replacement runner](replacement.sh) used the original bearer with GoodSentry image `sha256:6a3518668bc9f18e151ca39cfe67061ade50f4f0df41e59591cfea54efc9c993` on the same PostgreSQL as GlitchTip. Both services accepted the tested timestamps, nulls, and omitted fields. A malformed date was rejected, and requests with insufficient scope, foreign organization membership, or an unlinked project left the release unchanged.

GlitchTip read the final metadata set by GoodSentry from both its project and organization routes. The version, two project associations, original SDK event, commit ID, and deployment ID remained intact. Both services used the same database container, public URL, and client DSN with one active writer at a time.
