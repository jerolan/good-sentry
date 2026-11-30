# Find the release reported by an SDK

GlitchTip v7.0.0 records a named release when an SDK reports an error and associates the release with the project. Issue details show the first and last known releases. For an issue resolved in a named release, a recurrence in a different known release reopens the issue. [Release catalog API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/api.py) · [Release association and recurrence](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/process_event.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) sent a Go SDK exception with release `sdk-proof@1.0.0`. GlitchTip exposed the exact value on event `0a18873d0b4541c8835b3764cffc0837` and listed the release under the source project. The previous GoodSentry build displayed the error without a release link.

GoodSentry image `sha256:199d5b47bbfd09f3fa64dd35a35786e6877c1b9b13d11bc75cdc251f30381033` linked to the same version from the existing event. It registered `sdk-proof@1.1.0` from SDK event `9227bdc89a5d47518a91f05d7c22a611` and linked that event to the release page. GlitchTip read both releases and distinguished the first and last release on the same issue after switching back. It also returned the new release as the first release of a distinct issue created by GoodSentry. The control project listed neither version. The test kept one PostgreSQL database, public URL and SDK DSN with a single active writer.

The fixture issue started resolved in `sdk-proof@1.0.0`. GoodSentry kept it resolved when the same release recurred and when an event had no release. The event in `sdk-proof@1.1.0` reopened it and the reference read the reopened issue with its prior occurrences.

The native smoke reopened an event's release page before and after restart. A separate upgrade from `25eaa73` preserved the DSN, error, ignored issue state, CSP, browser context and feedback. The upgraded portal linked new event `53551ad8941f44aab417c3856060b009` to `upgrade-sdk@2.0`. Native events written before this change retain their original fields and have no stored release.

Manual release administration, commits, deployments and artifacts remain tracked in [#18](https://github.com/jerolan/good-sentry/issues/18) and the artifact flows.
