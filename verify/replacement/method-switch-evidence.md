# Change an existing HTTP monitor method

The scoped organization monitor PUT can switch between GET and POST. It
updates the selected monitor in place and retains its identity, creation time
and check history. The active worker still requires the operator's existing
explicit opt-in and evaluates the saved method at the next due interval.

The disposable service exposes one URL. A GET returns status 200 and GET text.
An empty POST returns status 202 and POST text. Each successful check therefore
depends on the saved method, even though the endpoint is unchanged.

The focused replay creates and checks a GET monitor on pinned GlitchTip v7.0.0.
GlitchTip changes that monitor to POST and records a successful check. GoodSentry
reads the same original configuration and history, switches the method to GET,
then back to POST and adds successful checks. Returning GlitchTip reads the same
monitor identity, configuration and records. The fixture verifies that read-only
and foreign tokens cannot apply the edit.

The full replacement replay keeps one PostgreSQL container, origin and original
SDK DSN. Immediate checks after editing and conversion involving other monitor
types remain separate flows.

## Observed on 2026-12-04 UTC

- **Documented.** The organization monitor PUT accepts an HTTP method and
  expected response at the existing monitor URL. [Pinned uptime API](https://gitlab.com/glitchtip/glitchtip-backend/-/tree/v7.0.0/apps/uptime) · [Uptime guide](https://glitchtip.com/documentation/uptime-monitoring/)
- **Reference observed.** GlitchTip v7.0.0, image index
  `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`, created GET monitor
  38 in monitor-method-fixture at 14:31:09.724Z and then edited it to POST.
  The authorized detail and check history showed successful GET and POST
  checks at 14:31:09.864Z and 14:31:10.088Z. The same PUT returned 403 for an
  org:read token and 404 for a project:write token from another organization.
- **Candidate verified.** The locally packaged Go 1.27.4 image
  `sha256:1090563d392acf8b94efe56d62cf756b9b7b357fe4b025e2c74337d39dc400f5` was built
  from this increment atop `47d6c90667287699368dc0b846c6bbc5f0bd454a`.
  It read both GlitchTip checks, denied both unauthorized requests without
  changing the settings, and preserved the ID, creation time and URL while
  editing POST to GET and back to POST. With the worker explicitly enabled,
  GET returned 200 and POST returned 202 with their matching bodies. The
  stored checks succeeded at 14:34:07.104Z and 14:34:10.104Z. On return,
  GlitchTip read the same monitor settings and all four checks.

The full [replacement replay](replacement.sh) used one disposable
PostgreSQL 18.7 container pinned to `sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328`.
The runner stopped each application before the other took over the same
loopback origin. The Sentry Go 0.50.0 fixture (tree `936c46ee5209eb33c73a9a730a73882c95cdeeea`)
kept its DSN for replacement/synthetic-backend. GoodSentry verified
the exception and captureSyntheticException frame for the original event
`17a7943b7c71433e9a4034712e30ad55` and for the new event
`6e5822dc1f434a3a8d5ec007d25454a8`, which returning GlitchTip also verified.

The VM used a dedicated private subnet because its default Docker address
pools were exhausted. The local candidate used the corresponding trusted
proxy subnet and was built natively with capped Go parallelism, then packaged
into the scratch runtime. GitHub Actions uses the repository Dockerfile.
