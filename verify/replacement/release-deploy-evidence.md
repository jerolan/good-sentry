# Record and read a release deployment

GlitchTip v7.0.0 links each deployment to an organization release. The public API exposes its environment, URL and optional start and finish times. The release endpoint includes the deployment count. [Deployment endpoints](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/api.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) registered deployment `1` in environment `blue-stage` for release `ship@2.0.0`. The pinned release endpoint reported one deployment. The previous GoodSentry portal had no deployment form.

GoodSentry image `sha256:13fa8bc9da97559899e53459444c58c4cc3abc17aa01a8be2859760e31e42c93` displayed the reference deployment with its original link and timestamps. The operator recorded deployment `2` in `green-stage`, with link `https://deploy.example.test/candidate`, start `2026-11-30T03:10:00Z` and finish `2026-11-30T03:15:00Z`. The control project could not open that release, and the scoped read account could not register a deployment.

After switching back, GlitchTip returned both deployment IDs and their original values. The release reported exactly two deployments. Both products used the same PostgreSQL database and public URL with one writer active at a time. The surrounding SDK regression kept the same DSN.

The native smoke preserved a deployment with a finish time and no start time after restart. An upgrade from `70073da` preserved the existing release metadata, DSN, error, CSP, browser context and feedback, and accepted the release's first deployment.
