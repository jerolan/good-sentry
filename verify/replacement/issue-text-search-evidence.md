# Search project issues by text and title wildcard

GlitchTip v7.0.0 uses the issue search index for whole words and adds a case-insensitive title match when the text contains a wildcard. The project, status, and environment criteria narrow the result. [Pinned search](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/services.py)

GoodSentry accepts text search on the project issue list alongside the existing status, environment, and sort controls. Shared mode searches the persisted GlitchTip index and native mode searches the issue title. Both use PostgreSQL English text search for plain words and support the title wildcard. The form accepts up to 1,000 characters.

The local fixture searches from an issue title with both whole words and a wildcard, checks that a partial word by itself produces no match, and checks project and status scope. It captures a distinct SDK exception through GoodSentry and looks for its original event ID and issue ID after switching back to GlitchTip. Search over additional SDK fields during GoodSentry ingest and structured query tokens are tracked under [issue triage](https://github.com/jerolan/good-sentry/issues/15).

On November 30, 2026, GlitchTip found the reference issues, GoodSentry found both those issues and the new SDK exception, and GlitchTip found the same new issue by whole words and wildcard after returning. The replacement used one PostgreSQL 18.7 container and kept the public URL and SDK DSN. The native smoke verified title search before and after restart, including empty results, filtered scope and an invalid query. This increment adds no migration.

Candidate image digest from the replacement run: `sha256:d83684c7417200f044803727851d5fbf06f3d5096133d430ed8ba7cd7862a370`.
