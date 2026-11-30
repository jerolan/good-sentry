# Search a project issue by its stored stack basename

GlitchTip v7.0.0 includes recent exception frame basenames in the issue search document. The filename terms come from processed events, and recurring occurrences extend the document. [Pinned index fields](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/process_event.py) · [Pinned search document update](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/migrations/sql/append_and_limit_tsvector.sql)

GoodSentry adds up to three names from the stored, scrubbed exception stack. Shared storage appends those terms using the existing GlitchTip PostgreSQL function and its 3,800-lexeme limit. Native storage matches the title together with the names from an individual occurrence. Earlier stacks from chained exceptions, other index fields and native conjunctions across multiple occurrences remain in [#15](https://github.com/jerolan/good-sentry/issues/15).

The fixture changes the filename of a secondary frame so the issue keeps its identity. It searches by each basename through the project filter, checks that directory text produces an empty result, and confirms that a filename removed by the configured project policy produces an empty result. The candidate also reads the earlier basename from the shared index.

On November 30, 2026, the previous candidate could find the first basename and omitted the second. The verified candidate returned the original issue with a count of two for each basename. The native smoke returned both filenames before and after restart. GlitchTip confirmed both event IDs and the same search results after it resumed on the original PostgreSQL 18.7 container, public URL and SDK DSN. The storage layout is unchanged.

The shared replacement candidate image digest was `sha256:32c81f35c973149c1c6d512963dd587743fc4afe0894df3417225deeab446536`.
