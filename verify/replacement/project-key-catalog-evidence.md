# List project keys through REST

The pinned GlitchTip v7.0.0 key catalogue orders keys by creation time with the newest first. It reports `X-Hits` and `X-Max-Hits` and publishes timestamp cursors for both directions. Its links preserve the requested page size and other query parameters. The catalogue uses the same project, key, and quota documents as the detail endpoint. [Reference route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/projects/api.py) · [Reference pagination](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/api/pagination.py)

On November 30, 2026, the prior candidate returned 401 for an authorized catalogue request. The verified build matched GlitchTip's key documents and totals over two-key pages. GlitchTip issued a cursor over four existing keys and GoodSentry resumed it after the switch. GoodSentry created two additional keys, issued its own cursor, and GlitchTip resumed it after switching back. Previous links restored the first page in both directions. The URL query kept `limit` and `status` through these transitions.

The catalogue accepted the three project read scopes where the organization role grants them. The regular member read with a read-scoped token. A member with a write-only token saw an empty list, as did requests for an unrelated project or an organization outside the caller's scope. An unrelated token scope returned 403. Both services resolved the scoped organization by slug and numeric ID. [Reference authorization](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/api/permissions.py)

The focused and full replays ran over one unchanged PostgreSQL 18.7 container, URL, and DSN. The full replacement run also verified the release catalogue. Native intake passed its separate public smoke. Cross-service cursor evidence covers distinct creation timestamps. Continuation through large groups of identical timestamps remains outside the measured cases.

The full replacement candidate image digest was `sha256:f8020060af2cd2b2584b769df74794aa81ceb814bfdb8d5dee9e3e41ff883576`.
