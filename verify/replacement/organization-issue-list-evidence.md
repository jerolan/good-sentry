# List an organization's active issues over REST

Pinned GlitchTip v7.0.0 listed unresolved, resolved and ignored issues across active projects, latest occurrence first. Both organization identifiers and both cursor directions worked at distinct timestamps. A member session and the three event token scopes read the same summaries. An authorized empty organization returned an empty list. Anonymous, wrong-scope and outsider controls kept their observed statuses. [Pinned list](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L431)

GoodSentry baseline 98dfd1b36d6335e8f494d548a19c2ae31ecb7a95 returned 401 to a valid event bearer on the known organization list. Focused candidate sha256:fa57abc27535f065c0681ded94607fd19e95ec73483c634334ad95eb8af65a24 returned the same older summaries and continued both pinned links. A new event in the second project became visible in the organization list. When GlitchTip took over again, it read the same new and earlier summaries and candidate cursors using the same PostgreSQL container, public URL and existing SDK DSNs.

The tracked replay compares complete old and new lists through two organization aliases and both cursor directions. Explicit project selection, additional order modes and search filters for this organization route have separate acceptance criteria.
