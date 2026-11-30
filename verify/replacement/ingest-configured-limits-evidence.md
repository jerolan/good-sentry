# Preserve configured intake limits

The pinned GlitchTip v7.0.0 reads `GLITCHTIP_MAX_UNZIPPED_PAYLOAD_SIZE` as the decoded byte limit and `DATA_UPLOAD_MAX_MEMORY_SIZE` as the request byte limit. If no wire override is set, the default is the larger of 15 MiB and the decoded limit plus 1 MiB. Plain envelopes use the smaller of the wire and decoded limits. Plain legacy store and CSP use the wire limit. GoodSentry applies those same settings during startup. [Reference defaults](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/settings.py) · [Reference envelope configuration](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/rust_ingest.py)

| Local case | Plain envelope | Plain store and CSP | Decoded gzip |
| --- | ---: | ---: | ---: |
| Both settings unset | 5 MiB | 15 MiB | 5 MiB |
| Decoded 6 MiB, wire 8 MiB | 6 MiB | 8 MiB | 6 MiB |
| Decoded 6 MiB, wire 5 MiB | 5 MiB | 5 MiB | 6 MiB |

On November 30, 2026, the previous GoodSentry build rejected a plain envelope one byte below the configured 6 MiB limit with HTTP 413. The candidate matched the reference one byte below, at, and one byte above all measured limits in the three cases above. GoodSentry read the reference's accepted captures and GlitchTip read every accepted event ID when it took over again. Each run used one unchanged PostgreSQL 18.7 container, URL, and DSN. Native GoodSentry verified the 6 MiB decoded and 8 MiB wire limits and read its accepted IDs after restarting.

The replay used ordinary plain and gzip requests. The separate 8 MiB Zstandard window cap still applies. The pilot had neither override variable configured. The release uses its current configuration. Additional codec boundary cases and per-key configuration remain in [#33](https://github.com/jerolan/good-sentry/issues/33).

The configured replacement image digests were `sha256:cf4bd3d053d911a000897c748a8e300ec6929045a216f846671646d773fc32bf` for the 6/8 MiB case and `sha256:1ddacce8d9a0e3a5714c899a64a2faaeaea968b74fb37cd54067cb859034802a` for the 6/5 MiB case. The unset-settings replay used `sha256:0dcbfceb630e2ef46254e45f1987e533c8a95754b5b6462cb7111002e61d30e4`.
