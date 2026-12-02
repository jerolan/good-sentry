# Create an organization and assign its first owner

Pinned GlitchTip v7.0.0 returned HTTP 201 when an ordinary account created the first organization with additional creation disabled. A second ordinary account received HTTP 403. The instance superuser could create another organization. With additional creation enabled, a token with `org:write` could create one and obtained a distinct slug when the display name matched an existing organization. The creator appeared as the only member and first owner. The pinned detail included open membership, enabled event intake, a zero throttle and empty team and project lists. [Pinned create API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L99)

Baseline GoodSentry 147afc62 returned HTTP 403 for the first signed-in request. The candidate uses the shared organization, membership and owner tables in one transaction. It applies the same first-organization, superuser and `ENABLE_ORGANIZATION_CREATION` policy. GoodSentry serializes the bootstrap check while additional creation is closed. The existing catalog reads the new membership under the creator only.

The two focused scenarios each used one PostgreSQL container and public URL. With additional creation closed, GoodSentry created the first organization and a superuser's organization. GlitchTip read both records and their original owners after switching back. In the enabled scenario, GoodSentry first read the organization created by GlitchTip, rejected an organization-read token for creation and created a second organization with a write token. GlitchTip returned the new organization's detail and matching creator membership. Both services preserved each owner's catalog.

Go tests, Go vet and independent source review passed.

Two simultaneous ordinary requests within GoodSentry created exactly one first organization when the setting was closed. The focused final closed replay used candidate sha256:b7da05ab05ca85d9e54edd435de5856f01b7db2c40924ed5343023ffbb77c619 and the enabled replay used candidate sha256:d68b171f163a7350e317985667d935b9729ce4247b75681f81d43dbe0a0c0629.

Native public functional smoke passed. The full replay passed with candidate sha256:3c508d53d7d14da1d5b5457f56e913075ad065255b8cbfd2cdfb52db960ee55a and preserved the PostgreSQL container, public URL and SDK DSN. It now checks that GlitchTip reads the new organization and its owner after switching back.
