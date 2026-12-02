# Create an organization team by REST

Pinned GlitchTip v7.0.0 created a team through an owner session and through an Admin's team write token. The response preserved slug casing, added the creator as the first member and returned an empty project collection. A Member and a read-only token received HTTP 403, and an outside account received HTTP 404. Invalid slug syntax returned HTTP 422. [Pinned team creation API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/teams/api.py#L145)

GoodSentry previously read the team catalog and refused an authorized create. It now applies the scoped write rule and inserts the team and creator membership in one statement. A duplicate submission returns HTTP 409. The pinned fixture returned 500 for a duplicate and kept one team.

Focused candidate image sha256:c60071cdfaff6a8074304f1a3e6e1f0e793b32a8c5b55f19f9088dafb806b972 created both teams and verified creator membership through the scoped catalog. Normal and concurrent duplicate submissions kept one team and one creator membership. Unauthorized and invalid submissions left the catalog unchanged. GoodSentry used a new team to create its first project. Returning GlitchTip read the earlier and new teams, creator membership, first project and original SDK DSN on the same PostgreSQL container and public URL.

The full local candidate image sha256:8737ae72d2a38de51c558108ee44b9e7f925b98e0c18ac8f064644762a76b89e created a team in a newly created organization, rejected a duplicate and checked the updated creator detail. The returning pinned service read the same team and creator membership. Full replacement preserved the PostgreSQL container, public URL and SDK DSN. Native smoke, Go tests, Go vet and independent scope review passed.
