# Remove another linked organization member over REST

Pinned GlitchTip v7.0.0 let a Manager with a `member:admin` bearer token remove a different linked Member by numeric organization ID. The first response was 204 and the retry was 404. A regular Member and Admin lacked delegated authority, a Manager could not remove the Owner, and tokens with only read or write scope were denied. [Pinned member DELETE](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L302)

The pinned PostgreSQL schema had three deferred foreign keys into an organization membership. They were the primary ownership relation, team membership and issue person assignment. Removing a linked membership cleared the team link and assignment. The account could sign in again, its other organization remained accessible, and the project, original event, key and DSN survived. GoodSentry baseline `eddd5e03` read the same historical state and returned 401 to the authorized DELETE.

GoodSentry takes the existing organization membership lock shared with role edits, locks the selected membership and checks the actor again. One transaction clears the exact person assignments and team links and removes the membership. The primary Owner is protected even against an equally ranked peer. Self departure, pending invitations and browser confirmation remain separate.

Focused candidate sha256:68ef2e0c52a5ecc5414df856fad06056c5fb6032ac66524b53bc8ce6015622c1 rejected a demoted Manager and foreign actor, returned one 204 and one 404 for concurrent requests, and preserved the active accounts, separate organizations, original projects and DSNs. Returning GlitchTip read both removed memberships, matching original and newer events with both issues unassigned. Full replacement candidate sha256:ccf5fa5569628c6c41a2955a3f35d767d195ab92d9533c1056b9349cbd6d776a, native smoke, Go tests and Go vet passed.

All mutations used a disposable local database. The writers alternated on the same PostgreSQL container, public URL and SDK DSNs.
