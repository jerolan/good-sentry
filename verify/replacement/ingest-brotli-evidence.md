# Capture Brotli-encoded SDK requests

The pinned GlitchTip v7.0.0 image accepted requests with `Content-Encoding: br` through envelope and store with HTTP 200 and CSP with HTTP 201. A short malformed stream returned HTTP 400 on each route. The previous GoodSentry implementation returned HTTP 415 for a valid Brotli envelope. [Pinned decoding contract](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/rust_envelope.py)

GoodSentry uses the standard Brotli reader from the Go module pinned at v1.3.0, with the existing 2 MiB request reader and 4 MiB decoded payload limit. Malformed Brotli returns HTTP 400, including on legacy store. Zstandard and complete body-limit parity remain in [#33](https://github.com/jerolan/good-sentry/issues/33). [Decoder source and API](https://pkg.go.dev/github.com/andybalholm/brotli@v1.3.0#NewReader)

On November 30, 2026, the replacement replay matched all six Brotli HTTP outcomes. GoodSentry read GlitchTip's three captures and stored three more. GlitchTip then read all six by the same event IDs. The project contained exactly the expected captures on each service. The PostgreSQL 18.7 container, URL, and DSN stayed the same. The native smoke read all three Brotli event IDs after restart. The replay also verified both deflate formats. No storage migration is required.

The shared replacement candidate image digest was `sha256:b0a4deab52f4789a95ec25c11ebb3b7528f506190f4940e37892c4378d8d221d`.
