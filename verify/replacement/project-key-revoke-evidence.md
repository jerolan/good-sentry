# Revoke a project key through REST

The pinned GlitchTip v7.0.0 accepts DELETE for an existing public key UUID within an authorized project. The operation requires `project:admin` and an organization role that grants that scope. It returns HTTP 204 for the selected key and 404 on a repeated request. GoodSentry applies the credential, role, organization, project, and UUID constraints in the same database statement that removes the key. [Reference API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/projects/api.py) · [Reference authorization](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/api/permissions.py)

On November 30, 2026, GlitchTip revoked a generated local key and GoodSentry revoked a second generated key on the same project after switching over. Both services rejected read and write tokens for this action. A regular member's token carrying read and admin together also received 403. Using the correct UUID under a different project returned 404. Before each authorized deletion, the scoped detail confirmed the target key still existed.

Each removed key disappeared from detail and catalogue and its DSN returned HTTP 401 when tested with an ordinary local store request. The sibling control key remained listed and accepted a new envelope on each service. Both historical records from the removed keys and the two control records remained readable by their IDs. GlitchTip verified the final state after switching back on the same PostgreSQL 18.7 container, public URL, and control DSN.

The focused replay, full replacement suite, and native public smoke passed. The full replacement candidate image digest was `sha256:694d7bf8cb014e1a5af355c5f948223dbc285a0ffc7d062583ff096baae3a200`.
