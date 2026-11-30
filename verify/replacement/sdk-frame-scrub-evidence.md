# Scrub captured frame text before storing and grouping

GlitchTip v7.0.0 applies the effective policy to the exception stack before it derives the issue location. For the Go SDK it uses the selected frame's module or filename and its function. [Pinned exception scrub](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/pii_scrubber.py) · [Pinned frame location](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/sentry/culprit.py)

GoodSentry applies that policy to the captured function, filename and module before storing the event and calculating its issue identity. It preserves the frame order, line numbers and in-app flags. The Go SDK fixture supplies a synthetic email in each frame field, then exercises an instance policy, a project opt-out, and an override that filters the filename by key. Additional frame data remains tracked in [#34](https://github.com/jerolan/good-sentry/issues/34).

On November 30, 2026, both services returned the same frame values and line number under each tested policy. The previous candidate stored the new occurrence under a different issue. The verified build kept the first and second SDK occurrences in the original issue under the global policy even though they used different addresses. GlitchTip confirmed both event IDs and the redacted location when it resumed on the same PostgreSQL 18.7 container, public URL and SDK DSN. The native smoke found both occurrences before and after restart. The storage layout is unchanged.

The shared replacement candidate image digest was `sha256:4c5f8155ea0d0d891da21d608973e1f541df1d0e8ad94caab2d674dec4c3e238`.
