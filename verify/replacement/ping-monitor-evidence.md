# Create, check and edit HTTP Ping monitors

Pinned GlitchTip v7.0.0 creates Ping when a valid monitor request omits the
type. The replay exercised that default and explicit Ping with the
existing organization write scope. The responder returned HTTP 503 to
HEAD and deliberately took longer than the monitor timeout for GET.

Both services marked a received HEAD 503 as reachable, measured response
time, recorded two timeouts before confirming downtime, and recovered on
a successful HEAD response. Both retained monitor identity and prior
checks when its settings were edited.

GoodSentry's existing HTTP uptime opt-in enables scheduled Ping together
with GET on self-hosted GlitchTip-layout instances. The proof used only the
disposable local responder. Returning GlitchTip read both monitors and
their timeout and recovery history on the original database and origin.

The previous revision 91d7dbab32af3e3185e523b9f1abffeb09dcad56 rejected an ordinary HTTP Ping monitor. The corrected
candidate passed the paired Ping and GET replays and native smoke with local
binary SHA-256 cedb8f11233f5e0c5cb7f470b560f39fa8b53ed42efca8547b6a93272582f404. Standard CI runs the normal Docker build.
