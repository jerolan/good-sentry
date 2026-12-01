# Read the signed-in owner's available backup codes

Pinned GlitchTip v7.0.0 returns available backup codes and their metadata to the owner of a browser session. It records the first view and preserves that timestamp on repeat reads. The response carries a no-store cache directive. An anonymous caller, a bearer-only caller and a pending second-factor session receive 401. An authenticated account with no recovery enrollment receives 404. [Pinned API schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry `088a432f` signed in the enrolled owner and returned 404 for their backup-code lookup. The focused candidate returned the same available values, metadata and order for generated and migrated records on the same PostgreSQL. It omitted an entry that GoodSentry consumed and the pinned reference omitted the same entry after switching back. The independent account remained isolated even when its browser request carried the enrolled owner's API token.

GoodSentry scopes the lookup to the browser session. It reads and marks the recovery record under a row lock so a concurrent code consumption keeps its effect. Both first-view timestamps persisted on the shared database and repeat reads preserved them. The code material stayed inside authorized responses and the disposable test fixtures.

The focused replay kept one PostgreSQL container and public URL, with candidate image sha256:897af2a4c49e7b36cc67edd1c0d22fc59352d743adc5784d4f51d8a5ed6077fa. Go tests, Go vet and the native public functional smoke passed.

The [full replacement](replacement.sh) passed with candidate image sha256:c054394c8a30a3c9174d5c90e89fc8e403d0a17526962f2fb0e547008b08cdd9. It verified the protected list for a migrated enrollment, repeat reads and denial during pending MFA, along with the original PostgreSQL, public URL, DSN and prior and new SDK records.
