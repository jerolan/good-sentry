# Delete a scoped organization team over REST

GlitchTip v7.0.0 returned 204 for an effective `team:admin` token using a numeric organization ID, then 404 on retry. An organization Admin could remove a team they had never joined. The Member, read-only and write-only tokens were denied, as was an actor from another organization. [Pinned DELETE](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/teams/api.py#L112)

The running pin had three deferred foreign keys into `teams_team`, from team memberships, team-project links, and issue assignments. After the pin deleted a team's only link to a project, the organization member, project, key, original public DSN, and issue remained usable. Baseline GoodSentry `1d4c32e2` returned 401 to the equivalent valid team-admin DELETE, establishing the missing public operation.

Focused candidate sha256:e9712d49058c5c22d70f3b4caf0d479762ae229183c17705005cbc5daf7db6b7 returned one 204 and one 404 for concurrent requests. A separate read-only lock fixture observed a DELETE wait in PostgreSQL, demoted its actor through the organization member API, and verified a 403 when the team lock was released. The candidate and returning pin verified the original linked and pending organization memberships, isolated the other organization, and preserved both projects and their original public keys and DSNs. Both incoming issue team assignments were cleared and both legacy SDK event IDs remained readable by the returning pin.

The focused legacy Python fixture joined zero of its two original issues after the swap. This exposed a separate default-grouping gap for legacy errors. The full replacement uses the proven Go SDK fixture to verify the original issue ID on each retained DSN and checks that deletion preserves issue status before a later recurrence reopens it.

Go tests, Go vet, local full replacement with candidate sha256:d585bd5885fc125b4ee4606751916313d95d91c0ed3b338d6a56977c89beff4b and native smoke passed. All team deletions and synthetic events used disposable local fixtures.
