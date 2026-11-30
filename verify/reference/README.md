# GlitchTip reference: server errors

This disposable Linux Docker Compose setup adapts the [official GlitchTip Compose sample](https://glitchtip.com/documentation/install/#docker-compose) in its all-in-one, PostgreSQL-backed mode without Valkey. PostgreSQL is not published; the web service binds only to a dynamically selected `127.0.0.1` port. Each invocation owns a fresh Compose project, network and volumes. Do not use a production Docker context, account, DSN, token, or data.

## Run

From the repo root, with Docker Compose, Bash, Python 3, curl, OpenSSL and Go installed:

```sh
bash verify/reference/reference.sh start
```

Use the printed `RUN_DIR` for later commands. Startup waits for HTTP and runs the documented Django migration check and superuser creation. On the printed URL, log in with `reference@example.com` and the password in `RUN_DIR/admin-password`. Use the public interface to create an organization, a team and a Go project. Copy that project's DSN and create a disposable account auth token in **Profile → Auth Tokens** with `event:read`.

If Docker reports exhausted predefined pools, identify an unused private CIDR against local routes and existing Docker networks, then pass that CIDR as the optional argument to `start`. Clean up the previous failed invocation with `stop RUN_DIR` first. The script creates a project-specific network with the requested subnet; it never prunes or modifies other networks. If a concurrent listener claims the selected port before Docker can bind it, stop the failed run and retry with a fresh invocation.

Build the fixture once. Keep the binary for the later DSN-only comparison:

```sh
RUN_DIR=/tmp/goodsentry-ref.REPLACE_ME
URL=$(bash verify/reference/reference.sh info "$RUN_DIR")
FIXTURE_DIR=$(mktemp -d)
(cd verify/reference/fixture && GOWORK=off go build -mod=readonly -trimpath -o "$FIXTURE_DIR/fixture" .)
read -srp 'Project DSN: ' DSN; printf '\n'
EVENT_ID=$(SENTRY_DSN="$DSN" "$FIXTURE_DIR/fixture")
unset DSN
read -srp 'Disposable auth token: ' TOKEN; printf '\n'
GLITCHTIP_AUTH_TOKEN="$TOKEN" python3 verify/reference/assert-event.py "$URL" ORG_SLUG PROJECT_SLUG "$EVENT_ID"
unset TOKEN
```

Do not treat the SDK event ID or an ingest success alone as receipt. The authenticated project-specific read must return the same occurrence ID, the expected exception value, and the `captureSyntheticException` stack frame. Optional UI cross-check: select the intended project, open the issue, select the observed occurrence and inspect its exception and stack.

Finish with `bash verify/reference/reference.sh stop "$RUN_DIR"`. That tears down only the named project and its disposable volumes. The fixture stays in `FIXTURE_DIR` for the candidate run. Remove that binary and directory when done. Never retain passwords, DSNs, tokens, or full sessions in the evidence.

## Public contracts

- [GlitchTip setup](https://glitchtip.com/documentation/getting-started/) and [error-tracking guide](https://glitchtip.com/documentation/error-tracking/): create a project, obtain its DSN and inspect occurrences.
- [GlitchTip integrations](https://glitchtip.com/documentation/integrations/): generate an auth token using the public UI.
- [Sentry Go SDK](https://docs.sentry.io/platforms/go/) and [project event API](https://docs.sentry.io/api/events/retrieve-an-event-for-a-project/): ingest a synthetic exception and read a project event by SDK ID.

See the [v7.0.0 observation](v7-evidence.md) and the [historical v6.2.6 observation](evidence.md). The historical recipe remains available in Git at revision 4943d120d708c92706e0e60b17013c9acfe9be84.
