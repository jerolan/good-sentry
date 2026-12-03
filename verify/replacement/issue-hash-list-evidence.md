# List grouping hashes and their latest event

Pinned GlitchTip v7.0.0 returned the two grouping hashes of a disposable merged issue, ordered by value, with each hash's newest matching event from the project. The ordinary member session and `event:read` bearer saw the same rows. Write-only and admin-only event tokens returned 403. An outside account returned 404, and a missing or emptied source issue in the authorized organization returned an empty page. The result included both cursor relations and counts. [Pinned hash list route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/hashes.py#L44)

GoodSentry baseline 7d6f4826e9cdf2873ccb547db2945da0a4555478 returned 401 to the authorized list. Focused candidate sha256:2e2a3560150513553e3b159e1930a2bbd81b52b88f112281ccf1e535dbb372b9 returned the two hash rows and latest event documents and followed the pinned next and previous cursors. A new SDK event advanced only the matching hash. Returning GlitchTip followed GoodSentry's cursors and matched the updated opening page. The apps used one unchanged PostgreSQL container, public URL, key and SDK DSN. Go checks and independent review passed.

The pinned merge seeded this read-only fixture. Merge and hash reassignment in GoodSentry have separate evidence requirements.
