# Search a project's active issue list by words or title wildcard

Pinned GlitchTip v7.0.0 found whole words in indexed issues and accepted a title wildcard. A partial word without a wildcard returned an empty result. Project, status and environment constrained results, totals and cursor links. [Pinned text matching](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L200)

GoodSentry baseline 4a8a42d65bc4ebaaaaed56b6c6a3eeb89fc8aaac returned 422 to the authorized text search. Focused image sha256:0aa50fce820d409f883c0dfdbf5ecfeff1c8d152467b13c8e702e60915c514de returned the same words, wildcard matches and both page directions. A new capture became searchable on the original SDK DSN. Returning GlitchTip read the same previous and new issue results and continued the two candidate links on one unchanged PostgreSQL container and public URL.

The list uses the stored full-text index and title match after applying project scope. The focus covers ordinary unquoted words, an optional leading basic status and a title wildcard. Other structured filters, quoted free-text syntax and direct event or short-ID lookup remain separate.
