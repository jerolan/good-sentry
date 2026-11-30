# Capture Zstandard-encoded SDK requests

The pinned GlitchTip v7.0.0 image accepted `Content-Encoding: zstd` with HTTP 200 on envelope and store and HTTP 201 on CSP. A short malformed stream returned HTTP 400 on each route. The previous GoodSentry implementation returned HTTP 415 for a valid Zstandard envelope. [Pinned decoding contract](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/rust_envelope.py)

GoodSentry uses the Go Zstandard reader pinned at v1.20.5. The decoder streams through the existing 2 MiB request and 4 MiB decoded-payload limits with a single decoder and an 8 MiB window cap. The decoder rejects frames that need a larger window with HTTP 400. GoodSentry returns HTTP 413 when the request or decoded body reader reports its byte limit. Decoder errors at a size boundary can also produce HTTP 400. End-to-end boundary equivalence remains in [#33](https://github.com/jerolan/good-sentry/issues/33). [Decoder API](https://pkg.go.dev/github.com/klauspost/compress/zstd#WithDecoderMaxMemory) · [Zstandard format](https://www.rfc-editor.org/rfc/rfc8878.html#section-3.1.1.1.2)

On November 30, 2026, the two services matched all six HTTP outcomes. GoodSentry read GlitchTip's three captures and stored three more. GlitchTip read all six by the same IDs after switching back. Both services showed exactly the expected captures on the unchanged PostgreSQL 18.7 container, URL, and DSN. The native smoke verified the three accepted IDs after restarting. Deflate and Brotli passed again in the same replay. No storage migration is required.

The shared replacement candidate image digest was `sha256:470a57df2448e822bd004f805265b8270c5fb48f1017f39507485411781a459b`.
