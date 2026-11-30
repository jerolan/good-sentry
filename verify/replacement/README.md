# Switch GlitchTip and GoodSentry on the same database

Run from the repo root on a Linux Docker host with Compose, Bash, Python 3, OpenSSL and Go:

```sh
bash verify/replacement/replacement.sh
```

On a host with exhausted Docker address pools, pass one unused private CIDR as the sole argument. The runner owns a disposable Compose project and keeps the same PostgreSQL container, database and connection URL throughout. Both services bind the same loopback URL in turn. One prebuilt Sentry Go fixture uses the same project DSN throughout. The runner checks the exact event IDs, exception and stack through the authenticated public interfaces, including a control project that must return 404 for each event.

GoodSentry selects the pinned schema with `GOODSENTRY_STORAGE=glitchtip-v7`. In this mode `goodsentry migrate` checks the existing GlitchTip migrations and relations. Run the pinned GlitchTip release's migrations before switching. Configure `DATABASE_URL` and `PUBLIC_URL` with the same database and public origin and set the GoodSentry operator credentials. Stop the active service before starting the other. Allow GlitchTip to finish ingesting queued events before stopping it.

Set `GOODSENTRY_GLITCHTIP_OPERATOR_EMAIL` to enable project creation in shared mode. The configured address must belong to an active GlitchTip account. Organization owners and managers can choose their organization’s teams. Organization admins can choose teams they belong to. The portal rechecks the selected team when it creates the project and its first DSN. The portal uses the configured GoodSentry operator credentials for sign-in.

The runner covers project onboarding and error inspection, ingestion and rollback within the existing event partition window. The GoodSentry operator can see projects across the shared database. GlitchTip provisions the event partitions used by this slice. Use the [feature map](../../docs/feature-map.md) for coverage of account permissions, partition maintenance, grouping, archived data and other workflows.

The shared operator can create and revoke DSNs in organizations where the configured GlitchTip account is an admin, manager or owner. An active DSN remains valid while a replacement is active. Revocation removes the key and leaves existing events available.

The native v6 server accepts one DSN per project. For a rollout from v6 to v7, start using additional keys once all serving instances run v7. A rollback to v6 accepts the one active native key selected as the fallback. Use v7 for projects whose clients depend on multiple concurrent keys.
