# Register a release before SDK traffic

GlitchTip v7.0.0 lets an authorized operator register a version for a project. Registering the same version again preserves the original source reference and release date. An SDK event can then use the existing release. [Project release endpoint](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/api.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) registered `ship@2.0.0` at the pinned GlitchTip API before any events in the project. A repeated request with a different source reference left its original reference and release date intact. The previous GoodSentry portal had no registration form.

GoodSentry image `sha256:eb750a5082f2b911b63504df322f6657bbd664cce6d0067d3db7b658d25fbecd` displayed that release and its original source reference. It registered `ship@2.1.0` with `refs/tags/ship-2.1.0`, preserved the metadata on retry and linked later Go SDK event `0ff317559f144f588b8417e4742d8340` to that release. An ordinary read-only account could view its catalog and received 403 on registration.

After switching back over the same PostgreSQL database, GlitchTip listed one record for each version with its original reference and returned the exact candidate event with the new release tag. The timestamps matched to the reference API's millisecond precision. The differences were 459 and 319 microseconds across the two interfaces. Within each interface, retrying preserved its timestamp exactly. The control project had no association with the new release. The SDK kept the same URL and project DSN with one writer active at a time.

The native smoke verified the metadata and event link before and after restart. An upgrade from `e729661` preserved the prior SDK release, DSN, error, CSP, browser context and feedback. The upgraded portal registered `upgrade-manual@3.0` and linked the new version to SDK event `3c5c8d4cd7b24fe3a0a0e95bae3d9957`.

Release editing, commit links and deploy records remain part of [#18](https://github.com/jerolan/good-sentry/issues/18).
