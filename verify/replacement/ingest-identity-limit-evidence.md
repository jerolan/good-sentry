# Apply the default plain intake limits

The pinned GlitchTip v7.0.0 routes plain envelopes through the decoded envelope limit and reads plain JSON for legacy store and CSP through the default request body limit. The reference accepted the exact byte limit below on each route. It returned HTTP 413 one byte over. The former GoodSentry build returned 413 even one byte below the 5 MiB envelope limit. [Reference defaults](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/settings.py) · [Reference JSON parser](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/api/parsers.py)

| Plain request | Inclusive bytes | Successful status | One byte over |
| --- | ---: | ---: | ---: |
| Envelope | 5,242,880 | 200 | 413 |
| Legacy store | 15,728,640 | 200 | 413 |
| CSP | 15,728,640 | 201 | 413 |

On November 30, 2026, GoodSentry matched both reference outcomes at one byte below, at, and one byte above each limit. The fixtures used valid JSON sized with whitespace. Each service stored six captures. GoodSentry read GlitchTip's captures and GlitchTip read all twelve by the same IDs after switching back. The exact project totals excluded the over-limit bodies. The PostgreSQL 18.7 container, URL, and DSN were unchanged. The native smoke also accepted each exact limit, rejected the next byte, and read its three accepted event IDs after restarting.

GoodSentry buffers plain requests within their transport limit before parsing. The compressed input and decoded output caps keep their previous values in this release. Compressed boundaries, configuration overrides, and per-key behavior remain in [#33](https://github.com/jerolan/good-sentry/issues/33).

The shared replacement candidate image digest was `sha256:7cb70e1505c045978e079a25a8b92e3b8dd69b4a8f3e5a8c44c72c4ba9725748`.
