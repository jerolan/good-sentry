# Edit existing Heartbeat and HTTP GET monitors

The pinned GlitchTip v7.0.0 monitor PUT edits the settings of a checked
monitor through its original ID. The shared replay exercised Heartbeat and
GET configuration, the project scope, threshold defaults and preserved
creation time and existing check history. The update response uses the
collection's three-field check projection.

GoodSentry used the same PostgreSQL and organization credentials and updated
both kinds of monitor. The active GET worker read its new expected status at
the next due check. Returning GlitchTip read the edited settings and history,
and the original heartbeat capability accepted another check-in.

The tested pinned Heartbeat payload includes an empty URL field explicitly.
Omitting that field on pinned v7.0.0 caused a not-null constraint failure
in the disposable reference. GoodSentry normalizes the unset Heartbeat URL
to an empty value while retaining its existing capability.

This evidence covers settings edits within each existing monitor type.
Conversions between types and the pinned immediate GET recheck on save
remain separate behavior.

The previous revision 69f5d6a8aa515f8c88769bb20d40bd4b54225af8 did not serve the authorized monitor PUT. The
corrected candidate passed the focused replay and native smoke with local
binary SHA-256 0dcd36ab72f7b86bc699a78ec5ddad5f2548a0ddba39db69908b5e9e76e5a9d2. Standard CI runs the normal Docker build.
