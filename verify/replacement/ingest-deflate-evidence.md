# Capture deflate-encoded SDK requests

The pinned GlitchTip v7.0.0 image accepted zlib-wrapped and raw deflate on envelope, store, and CSP. The first two returned HTTP 200; CSP returned 201. A short malformed deflate body returned 400 on each path. [Pinned decoding contract](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/rust_envelope.py)

GoodSentry tries the wrapped and raw formats over the same bounded request bytes. Each attempt uses the existing decoded-size limit. A decoding failure reaches the client as HTTP 400 before processing an event. The fixtures check each valid encoding by reading its event in the intended project and check that the malformed submissions have no corresponding issue. Complete body-limit parity and the other encodings remain in [#33](https://github.com/jerolan/good-sentry/issues/33).

On November 30, 2026, the prior candidate returned HTTP 415 for a valid wrapped request. The verified run matched GlitchTip's status for every combination of transport and stream. Each accepted capture remained readable by ID after the switch back to GlitchTip on the same PostgreSQL 18.7 container, public URL and DSN. The native smoke checked the original IDs after restart. Existing gzip and plain JSON storage fixtures also passed. The storage layout is unchanged.

The shared replacement candidate image digest was `sha256:850ff729d936fb5e2e20d7e9024a5143f8f1da92d050a4ade9f44fe5adc0d1e9`.
