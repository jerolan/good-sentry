# GlitchTip v7.0.0 on local PostgreSQL

On 2026-11-30 UTC, `bash verify/reference/reference.sh start 10.147.81.0/24` started the pinned Linux amd64 reference. PostgreSQL 18.7 reported healthy, `./manage.py migrate --check` passed, and `GET /_health/` returned 200. `GET /api/settings/` returned version 7.0.0, enabled features `logs`, `uptime` and `email`, and disabled billing. `GET /api/openapi.json` returned the REST route schema. That schema identifies available routes. The checks below exercised specific operations.

| Operation | Public result |
| --- | --- |
| Open the login page and log into the disposable account | `GET /login` returned 200. `GET /_allauth/browser/v1/auth/session` returned 401 before login. `POST /_allauth/browser/v1/auth/login` returned 200. |
| Create organization, team and project and obtain its DSN | The authenticated API created `goodsentry-reference`, team `parity-team` and Go project `synthetic-backend` with HTTP 201. `GET /api/0/projects/goodsentry-reference/synthetic-backend/keys/` returned 200 and the project DSN. |
| Authenticate an event read | `POST /api/0/api-tokens/` created a token scoped to `event:read`. A separate attempt using only `project:read` received 403 from the event endpoint. |
| Capture and retrieve the exact exception | Sentry Go v0.50.0 fixture tree `b312fa27103bd845bcdf6325c9800e87e4e270b3` captured `acf15179f810442fb6f98e9ba2e27069`. `assert-event.py` retrieved it from `/api/0/projects/goodsentry-reference/synthetic-backend/events/acf15179f810442fb6f98e9ba2e27069/`. The response returned matching event ID, issue `2`, message `goodsentry reference: synthetic backend exception`, and frame `captureSyntheticException`. |

## GoodSentry on its own PostgreSQL schema

On the same date, `verify/candidate/smoke.sh` passed using the same prebuilt fixture, with a locally generated GoodSentry DSN for each test project. The image built from the code at `4943d120d708c92706e0e60b17013c9acfe9be84` was `sha256:d355d5a934e4da7a7f360fc87c568a91db55e8a2c18e4e2a271309fd52018d50`. The authenticated project pages exposed the expected message, named stack frame and exact event IDs `1058d76ad6c5484e8c60f45b99feec0d` and `b81423c6559441f3bd0267ad94a0d2ae` in their respective projects after a restart. The receiver recorded an accepted webhook and a simulated delivery failure. Both events remained readable. The [same-database run](../replacement/evidence.md) records the subsequent replacement proof. GlitchTip webhook delivery remains pending.

See the [feature map](../../docs/feature-map.md) for the scope and evidence by flow.
