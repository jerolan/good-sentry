# Record a heartbeat check-in on its existing URL

A client can report a heartbeat to its existing v7 check-in URL. The response
contains the time and successful state with no failure reason. The monitor's
first successful check establishes the state transition time. Further successful
checks appear in its history and preserve that transition time.

## Reference and replacement evidence

- [Pinned GlitchTip v7](../reference/v7-evidence.md) receives two check-ins
  for one monitor, and the second monitor is still waiting for its first check.
  The public detail contains the saved checks and status. An unknown local URL
  returns 404.
- [The public-interface fixture](heartbeat-checkin.py) switches to GoodSentry
  and reports successful checks at both unchanged URLs. GoodSentry reads the
  earlier checks, records both the first and repeated check-ins, and exposes
  each history with its original transition time. GlitchTip then reads the
  newer checks and continues to accept both URLs.
- [The replacement runner](replacement.sh) checks the existing hourly aggregate
  against the number of persisted checks at each stage. It also confirms that
  GoodSentry added the previous weekly check and aggregate ranges to the
  existing partition trees. The applications use one writer at a time on the
  same PostgreSQL instance and public origin. The standard regression reuses
  the original SDK DSN.

GoodSentry commits the check, hourly counter, and status update in one statement.
Partition maintenance adds compatible ranges to the existing tables. Monitor
scheduling, overdue detection, and notification delivery remain separate flows.

The previous GoodSentry revision 70e01a3eed988a8a4a851479c0f200b3d7587160 returned HTTP 401 for an ordinary
check-in at the existing URL. The focused passing image was sha256:788deae6a4aaa709568a866bb11ac6b032e5d9077bbb3ab3915b34325954b8c6.
Native public smoke passed.
