# Browser SDK errors, messages and context

The [browser fixture](../fixtures/browser_sdk.py) serves the official Sentry Browser SDK 11.7.0 from a loopback page on a different port from ingest. It verifies the SDK bundle by SHA-256 before use. Chromium runs the standard error integration, triggers an uncaught exception from the fixture function and calls `captureMessage`. Both events include a named context and a manual breadcrumb. The fixture separately checks that the envelope route permits a browser preflight for POST. [Sentry browser SDK](https://docs.sentry.io/platforms/javascript/) · [Breadcrumbs](https://docs.sentry.io/platforms/javascript/enriching-events/breadcrumbs/)

On 2026-11-30 UTC, the project API in the pinned GlitchTip v7.0.0 reference returned both browser events, including the named stack frame, formatted message, `parity_fixture` context and the breadcrumb's category, message and structured data. The previous GoodSentry build returned 401 on the envelope preflight.

| Source of event | Exception ID | Message ID |
| --- | --- | --- |
| GlitchTip before replacement | `8e9fc81ebc8b40d08b1ea43aed43912b` | `85e66dd59a824938a1ee3a5b61c8f939` |
| GoodSentry during replacement | `e1329aaad5fb4cda81941829a6ede9c6` | `21009ec19481407b99fd9197767680d6` |

The [replacement runner](replacement.sh) tested GoodSentry image `sha256:4e06a194cfaa8570a7033b2f14d60b18b5aaaa565023bc6f4c15d0c07c53da52`. GoodSentry displayed all four IDs in the intended project with the observed detail. GlitchTip returned all four after switching back and returned 404 for the control project. The runner kept the same PostgreSQL, URL and SDK DSN. It verified one active writer throughout and repeated the Go SDK, legacy store and CSP checks.

The native smoke run also retrieved its exception `a8ba926b1b5449bd997ae06df40dca29` and message `dd42b183f8f2489ab8cdaa0f5bb84d5d` after a restart. A separate upgrade from `78e1fb7` kept the original native DSN, Go exception and CSP event in the same PostgreSQL database.
