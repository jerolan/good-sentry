# Project environments

GlitchTip v7.0.0 registers named environments from SDK events. Its project environment API lists visible, hidden or all entries and updates an entry's visibility. Event details expose the environment as a tag. [Environment API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/environments/api.py) · [Event schema](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/schema.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) sent a Go SDK event with environment `reference-preprod` using the existing DSN. In GlitchTip, event `14b83f9f6fa8449fbeb57492eb174a72` exposed the environment tag. An authenticated visibility update placed the environment in the hidden list, and the control project had no corresponding entry. The previous GoodSentry portal returned 404 for the environment list.

GoodSentry image `sha256:53d3a754ea9f18c5b151c47600baa551142c8d14e241f3ecea0c8063c1217b79` read that event and hidden entry, showed the reference environment again, and ingested Go SDK event `bb9d28cb248b4fab88f0f5eeb8758f68` with environment `candidate-preprod`. The operator hid that new environment in the portal. After switching back, GlitchTip listed the updated reference and candidate environments under their expected visibility, returned the exact environment tag and stack for the candidate event, and excluded the entry from the control project's list. The runner preserved the database, URL and SDK DSN with one writer active at a time.

The native smoke kept an environment hidden after another SDK event arrived and after restart. Both occurrences displayed the original name. A native upgrade from `700caae` kept the original DSN, SDK event `057c98dd185749c0bf8cbcceede9f90f`, CSP event, browser context and linked feedback. Native events written by earlier releases have no recorded environment value.

Issue-level environment filters and tag summaries remain part of [#15](https://github.com/jerolan/good-sentry/issues/15). The organization environment catalog is tracked with the organization flows.
