# First same-database replacement proof

On 2026-11-30 UTC, `bash verify/replacement/replacement.sh 10.147.83.0/24` passed. GlitchTip used the [pinned v7.0.0 image](../../docs/feature-map.md#referencia-fijada), PostgreSQL 18.7 and the Sentry Go v0.50.0 fixture from tree `b312fa27103bd845bcdf6325c9800e87e4e270b3`. The locally tested Linux amd64 GoodSentry image was `sha256:b3f45882e8c248ea8af8ec166c1725f56410e8009d5eea89f1c7be4bae9629f7`.

| Step | Result in the authenticated public interface |
| --- | --- |
| GlitchTip before the switch | The project event API returned occurrence `0882eecd0d284e58b5617efe5eecfbd1` in `replacement/synthetic-backend`, issue `1`. |
| GoodSentry | The portal showed the existing project and exact same DSN, the original occurrence, and new fixture occurrence `17464909bb37452bb940cecb9c802cdb`. |
| GlitchTip after the switch back | The project API returned both exact IDs, in issues `1` and `2` respectively. |
| At each applicable read | The occurrence showed `goodsentry reference: synthetic backend exception` and frame `captureSyntheticException`. The control project returned 404 for each tested cross-project read. |

The runner checked that PostgreSQL kept the same container identity and used the same database URL for both services. The test kept the same public URL and exact fixture DSN. Both switches verified that the outgoing service had stopped before the incoming service started. The runner creates and removes its disposable Compose project. It does not copy, back up, export or import data during the switch.

The same test on the previous GoodSentry build failed when the existing GlitchTip project was absent from the portal. The final run passed with the optional shared schema adapter and UUIDv7 supplied by GoodSentry. It exercised one exception flow within a current event partition. Reference-compatible grouping of these two events and the partition maintenance needed for extended operation remain tracked in [#15](https://github.com/jerolan/good-sentry/issues/15) and [#29](https://github.com/jerolan/good-sentry/issues/29).
