# Candidate public functional smoke

Run `bash verify/candidate/smoke.sh [FIXTURE_BINARY]` with Docker Compose, Bash, Python 3 and Go. The optional executable is the unchanged Sentry Go fixture from [the reference recipe](../reference/README.md). The script builds GoodSentry from the root Dockerfile.

On one disposable PostgreSQL, the pinned reference creates two projects in separate organizations, with one SDK event and one alert rule per project. GoodSentry starts through its normal entrypoint, opens each account's project and Alerts, captures another SDK event on each original DSN and restarts. The script checks all event IDs, exception text, named stack frames and isolation. After GoodSentry stops, the reference reads the full set of events. Both applications use the same database and public URL throughout.

The smoke also checks that ordinary startup rejects an empty database and one with an incomplete Alerts relation. Those checks use only the disposable PostgreSQL. Each run owns its Compose project, network, volume and candidate image. Run it using local Docker, and set `SMOKE_SUBNET` to an unused private CIDR if the default address pools are exhausted.

The [native-schema smoke evidence](evidence.md) describes the earlier candidate and webhook receiver. Reproduce that historical run from its recorded revision.
