# Switch GlitchTip and GoodSentry on the same database

Run from the repo root on a Linux Docker host with Compose, Bash, Python 3, OpenSSL and Go:

```sh
bash verify/replacement/replacement.sh
```

On a host with exhausted Docker address pools, pass one unused private CIDR as the sole argument. The runner owns a disposable Compose project and keeps the same PostgreSQL container, database and connection URL throughout. Both services bind the same loopback URL in turn. One prebuilt Sentry Go fixture uses the same project DSN throughout. The runner checks the exact event IDs, exception and stack through the authenticated public interfaces, including a control project that must return 404 for each event.

GoodSentry checks the existing schema during ordinary startup. The [replacement runner](direct-start.sh) starts one application container directly after the reference stops. It checks the image, the default command and the absence of a storage selector, then confirms the same container stayed up without restarts before switching back. Provision the disposable database with the pinned GlitchTip release for this test. Configure `DATABASE_URL` and `PUBLIC_URL` with the same database and public origin and set the GoodSentry operator credentials. Allow GlitchTip to drain queued events and stop it before starting GoodSentry. Stop GoodSentry before starting GlitchTip again.

Set `GOODSENTRY_OPERATOR_EMAIL` to enable project creation through the operator portal. The configured address must belong to an active account in the existing database. Organization owners and managers can choose their organization’s teams. Organization admins can choose teams they belong to. The portal rechecks the selected team when it creates the project and its first DSN. Shared operator write routes use the configured GoodSentry Basic credentials.

The runner covers project onboarding and error inspection, ingestion and rollback within the existing event partition window. The GoodSentry operator can see projects across the shared database. GlitchTip provisions the event partitions used by this slice. Use the [feature map](../../docs/feature-map.md) for coverage of account permissions, partition maintenance, grouping, archived data and other workflows.

The shared operator can create and revoke DSNs in organizations where the configured GlitchTip account is an admin, manager or owner. An active DSN remains valid while a replacement is active. Revocation removes the key and leaves existing events available.

## GoodSentry configuration for the one-time cutover

Supply the existing values under the GoodSentry settings used by the new revision. Set the target configuration as part of the separately authorized cutover in [spec #9](https://github.com/jerolan/good-sentry/issues/9). Keep the original database connection, public URL, SDK DSNs and account-token signing secret.

| Existing setting | GoodSentry setting |
| --- | --- |
| `GLITCHTIP_ENABLE_LOGS` | `GOODSENTRY_ENABLE_LOGS` |
| `GLITCHTIP_ENABLE_UPTIME` | `GOODSENTRY_ENABLE_UPTIME` |
| `GLITCHTIP_PII_SCRUB_DEFAULT` | `GOODSENTRY_PII_SCRUB_DEFAULT` |
| `GLITCHTIP_MAX_UNZIPPED_PAYLOAD_SIZE` | `GOODSENTRY_MAX_UNZIPPED_PAYLOAD_SIZE` |
| `GLITCHTIP_ENABLE_DUCKDB` | `GOODSENTRY_ENABLE_ARCHIVE` |
| `GLITCHTIP_COLD_STORAGE_DIR` | `GOODSENTRY_ARCHIVE_DIR` |
| Existing account-token signing secret, previously `GOODSENTRY_GLITCHTIP_SECRET_KEY` in GoodSentry | `GOODSENTRY_ACCOUNT_SIGNING_SECRET` |
| Existing operator account email, previously `GOODSENTRY_GLITCHTIP_OPERATOR_EMAIL` | `GOODSENTRY_OPERATOR_EMAIL` |

Use the existing values of `DATA_UPLOAD_MAX_MEMORY_SIZE` and the optional email relay settings. The archive directory points to the existing files mounted in the GoodSentry container. The [disposable Compose recipe](compose.yaml) maps the reference-side settings to the candidate for tests.

The existing public query parameter `glitchtip_key` stays byte-for-byte compatible for previously issued CSP URLs and configured OpenTelemetry collectors.

## Browser sign-in

Open `/login`. Operator sign-in accepts `PORTAL_USER` and `PORTAL_PASSWORD`. The same form accepts active database accounts using the pinned release's default PBKDF2-SHA256 password format and limits the view to organizations where the account is a member. Account sessions use the existing organization and project permissions. A password change or an enabled second factor invalidates the session. Sessions expire after eight hours or when the serving process restarts.

For a self-hosted TLS proxy, set `GOODSENTRY_SIGNIN_PROXY_CIDRS` to the immediate proxy's network prefixes. Forward the public host and HTTPS scheme from that proxy and restrict direct access to the application port. Railway deployments use the Railway HTTPS edge when no public TCP proxy is configured. The local Docker checks publish the port to loopback and trust their private test bridges. [Railway networking requirements](https://docs.railway.com/networking/public-networking/specs-and-limits)

Error ingestion uses the same configured proxy prefixes to read the client address from X-Forwarded-For. Configure only the networks of proxies you operate. The first untrusted hop from the right determines the address. Direct connections use the socket peer. When the address is public, either the organization or the project can require masking (IPv4 /24 and IPv6 /64). If both settings are off, the event can contain the full address. See [network address checks](network-event-ip-evidence.md).
