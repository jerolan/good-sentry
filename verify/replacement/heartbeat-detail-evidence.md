# Read an existing heartbeat monitor and its recent checks

The feature reads the v7 monitor detail endpoint with an authorized session or an explicit
`org:read` token. Clients can inspect an existing heartbeat monitor,
its status, the original check-in URL, and the most recent 60 checks. Each
check includes its timestamp, state, optional reason, and optional response
time. A monitor that has never received a check returns an empty history and
null status.

## Reference and replacement evidence

- [Pinned GlitchTip 7.0.0](../reference/v7-evidence.md) supplies the reference service.
  Its [uptime documentation](https://glitchtip.com/documentation/uptime-monitoring/)
  describes passive heartbeat reporting. The reference API defines the
  authorized monitor detail and supplies recent checks newest first.
- [The public-interface check](heartbeat-detail.py) creates an organization,
  a project, and two heartbeat monitors using the reference API. It reports
  61 check-ins to the first monitor's actual local heartbeat URL. It observes
  the newest 60 and verifies the first check still supplies the current state
  transition date. The second monitor is unassociated and receives no check-ins.
- [The replacement runner](replacement.sh) switches from GlitchTip to
  GoodSentry on the original PostgreSQL instance and origin. It compares
  complete documents, including the original check-in URL, timestamps, and
  history. The organization numeric ID and slug produce the same response.
  It checks owner access with an organization token and a login session,
  then checks requests without authentication, with the wrong token scope,
  with a different account, and with an absent monitor.
- After switching back to GlitchTip, the same heartbeat URL accepts one more
  check-in and prepends it to the bounded history. The standard replacement
  suite also verifies the original SDK DSN and other retained application data.

GoodSentry reads the existing v7 monitor and check tables. This increment
adds no monitor writes, scheduler, or schema changes. Subsequent uptime work
covers monitor management, check-in writes, overdue and recovery behavior,
active checks, and status pages.

The previous GoodSentry revision 43d59c848b59751704a85fea6ec0f2fc29053cba returned HTTP 401 for
an authorized monitor detail request. The focused passing GoodSentry image
was sha256:ca42c6d05d49df5b7e3fe426836e55470a55de6b9a02f28451fe402dafbc0b9b. Native public smoke passed.
