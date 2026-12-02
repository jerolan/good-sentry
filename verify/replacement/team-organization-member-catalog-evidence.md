# Team member catalog

Pinned GlitchTip v7.0.0 filtered the organization member catalog to links with the requested team. It returned linked and pending members, allowed the standard member scopes, and kept a matching team slug in a foreign organization isolated. Empty, missing, and out-of-scope targets returned an empty catalog. Slug and numeric organization paths returned the same documents. The reference followed forward and backward cursors on distinct creation timestamps. [Pinned team member API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L175)

The baseline returned HTTP 401 on an authorized team roster request. The candidate routes team and organization catalogs through the same membership and scope checks. The team route counts and pages only memberships linked to the named team in the selected organization.

Focused candidate image sha256:6acb54dc2bd4d2adeed85c2fe06dfcf821f1774eb4a8d4d1940f2973b2629737 returned the same three team documents with both linked and pending members. The fixture verified session and bearer access, an alternate team, a matching slug in a different organization, and unchanged empty results. GoodSentry continued a pinned cursor and returning GlitchTip continued both GoodSentry cursor directions. The original PostgreSQL container and public URL stayed identical. The organization-wide member catalog and cursor regression passed with candidate image sha256:006284f58459e98b634642474854aa1f41daecc7290e45304dc1b71244890255.

Go tests, Go vet, and independent review passed. Full CI reads two original membership identities using the same member token and checks the missing-team result before and after switching on the same PostgreSQL, public URL, and SDK DSN.

The initial full integration fixture reused a synthetic project-test organization with no primary-owner row. Pinned GlitchTip returned HTTP 500 while projecting that member schema. The full regression now creates an organization, a team, and a pending team invitation through GlitchTip's public API, then compares both the linked primary owner and the pending member.
