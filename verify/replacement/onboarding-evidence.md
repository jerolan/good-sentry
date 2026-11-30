# Create a project in an existing team

GlitchTip v7.0.0 exposes project creation within an existing team and returns the project's public DSN through its key endpoint. The [reference run](../reference/v7-evidence.md) observed creation through the pinned API. [GlitchTip project API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/projects/api.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) created the `onboarding` team in GlitchTip. In the GoodSentry portal, the configured operator selected that team and created **Onboarded Service** with slug `onboarded-service` and platform `go`. The portal displayed its DSN and showed the Sentry Go SDK exception `2aa0b12253044e26845cb2658ed8619b`. After switching back, GlitchTip returned project `3` in the same team with the same slug, platform, DSN and exception. The existing project continued to pass the bidirectional error and control-project checks.

GoodSentry image `sha256:0a639bf35d2e04cf2043ff239ea7efb423aa93eefd9b19d33ca3f97d0f10c04d` and the [pinned reference](../../docs/feature-map.md) used the same PostgreSQL database and public URL, with one writer active at a time. Before the change, the replacement test stopped at project creation because the shared portal had no creation form.

The [native smoke](../candidate/smoke.sh) passed for project creation with an explicit team, slug and platform and for existing name-only callers. A separate native migration from `ed767b9` preserved the exact DSN, SDK event `e9aa1455a8904627b003cae24506e3a7`, CSP report, two browser occurrences with breadcrumbs and linked feedback. The existing project appeared in the default team after migration.
