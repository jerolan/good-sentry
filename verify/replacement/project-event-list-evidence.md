# List stored project errors through REST

Pinned GlitchTip v7.0.0 listed the error documents from newest to oldest by server UUID across separate issues in the project. Numeric and slug organization paths returned the expected data. The public paginator offered previous and next relations, result counts and an advertised 1,000-result counting cap. An outside account and a missing project returned an empty 200 page. Wrong event scope returned 403 and malformed cursor or limit returned 422. [Pinned list route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/events.py#L309)

GoodSentry baseline dd31b051c858ebdea6ea71bbbc1ffcc131ea1fd1 returned 401 for the authorized project list request. Focused candidate sha256:99f8df3400c106773f2b5efa96458af6d3087b96c591941f77bc93a6c64d0e81 reused the scoped base detail documents. The reference and candidate continued each other's previous and next cursor paths and preserved the expected event order and counts. GoodSentry captured a new ordinary error on the existing SDK DSN. Returning GlitchTip read the new row and both original rows on the same PostgreSQL container and public URL. Go tests, Go vet and independent review passed.

Issue-scoped routes, archived data, cleanup transitions and other event shapes remain tracked separately.
