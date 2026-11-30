# List API tokens for the signed-in account

GlitchTip v7.0.0 served `GET /api/0/api-tokens/` to a signed-in browser account. Each row has a numeric ID, label, creation time in UTC, scopes in their stored bit order, and the account's token. An anonymous request and a request with only a bearer token received 401. The previous GoodSentry build at `d187afb7` returned 404 for the signed-in list. [Pinned API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/api_tokens/api.py) · [Pinned token schema](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/api_tokens/schema.py)

The replay created tokens for two disposable accounts through GlitchTip and signed in afresh at each service switch. A third account with no tokens returned an empty list and zero hits. Both services returned the same IDs, labels, timestamps, scopes, and SHA-256 digests of token values. Neither service returned the first account's tokens to the second account, even with a first-account bearer value attached to the second account's valid session. Token fixtures use digests for comparisons and retain raw values only in the request process.

Both services followed next and previous links, exchanged cursors, and preserved the query parameters, the public URL and the exact counts. The replay used distinct creation timestamps. GoodSentry required an active account session and marked responses `Cache-Control: no-store`. Anonymous, bearer-only, Basic operator, and signed-out requests received 401. Invalid pagination received 422. The catalog is available in shared storage mode.

A focused replay with a historical whole-second timestamp confirmed that the pinned renderer omits the fractional suffix at exact seconds and that GoodSentry preserves the same representation. The focused candidate image digest was `sha256:8c6917164583a30ee5a731503e2c3c4768d3a88eafd6176486ba69b7b5b8655d`.

The full same-database replay and native public smoke passed. The full replacement candidate image digest was `sha256:8bbc4b6e3af3f7a572c2ec45af4bca431f525e8ab195e4b80946953a0294e1e7`.
