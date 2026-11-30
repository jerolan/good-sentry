# Legacy JSON error intake through store

GlitchTip v7.0.0 declares `POST /api/{project}/store/` for a single JSON error event. The pinned release returns the client ID as `event_id`. Its API parser handles plain and compressed bodies. [Store route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/api.py) · [JSON parser](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/api/parsers.py)

On 2026-11-30 UTC, the [local HTTP fixture](../fixtures/legacy_store.py) posted a Python-shaped exception with the existing test project's DSN. The fixture checked HTTP 200 and the exact `event_id` in the response, and HTTP 422 for a retry of the same event. The [replacement runner](replacement.sh) then checked the occurrence ID, `goodsentry reference: synthetic backend exception`, and frame `captureSyntheticException` through the authenticated public API or portal. It also checked cross-project reads returned 404.

| Verification | Result |
| --- | --- |
| Previous GoodSentry | GlitchTip accepted and returned the plain JSON event. GoodSentry could display it after switching to the same PostgreSQL, but had no public `store` endpoint to accept the new fixture event. |
| Plain JSON on the shared database | GoodSentry image `sha256:57f59b61aa5420f4f58f53f3f1527c77b7883a1a1636be80b637de6c1ba931d8` read the GlitchTip event `b2056755000d44169e977794395ed630` and wrote `5636ed3d6fad4808ab10e766b237ba1e`. After switching back, GlitchTip returned both exact IDs. |
| Gzip on the shared database | GoodSentry image `sha256:3121bdefaabf24ceb59684536742e85630da8c235c3e35e9d0ae3da27bc00b50` read the GlitchTip event `83b005d05596471eaeb999b392016ae7` and wrote `662429f2bd67407b9baed93d2063e9d1`. GlitchTip read both exact IDs on return. |
| GoodSentry native PostgreSQL | Image `sha256:978ee78dad61ecbe852e61348ed2ccdacea16948576b5378848156e6a255ed92` accepted plain JSON event `99b46f0dc61b41eda236509dd70bb822` and showed the message and stack before and after restart. Modern Go SDK ingestion, webhook behavior, and project isolation passed in the same run. |

All requests used disposable local fixtures. This flow verifies the HTTP contract for an exception. Browser SDK behavior and the remaining transport limits have their own flow evidence in the [feature map](../../docs/feature-map.md).
