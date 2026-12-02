# Read the latest stored error for an issue

Pinned GlitchTip v7.0.0 returned the same issue event document from the bare route, the organization slug route and the numeric organization route. It selected the newest occurrence in the issue, retained the preceding occurrence and attached the report addressed to its server UUID. A later event in a separate issue did not change the selection. The fixture verified ordinary member session access, all three event token scopes, insufficient scope, and outside organization and missing-issue responses. [Pinned latest routes](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/events.py#L244)

GoodSentry baseline 682946dc6fff92b473ed816cfdb7c90f93f84d06 returned 401 for both authorized routes. Focused candidate sha256:a7a06d182e1c82cd68c3de52eb7f94d289d8df04d86b124f86816fb0f3023427 returned the same pinned document through all aliases. It captured a new event on the original SDK DSN and returned its exact issue, older sibling and newest position. Returning GlitchTip matched the new document and read the prior report. The same PostgreSQL container, public URL and SDK DSN served both apps. Go checks and independent review passed.

This fixture covers ordinary errors in hot PostgreSQL. Archived lookup and deletion transitions have separate evidence requirements.
