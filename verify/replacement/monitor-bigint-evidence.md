# Preserve bigint monitor IDs on the shared v7 database

GlitchTip v7.0.0 declares the monitor primary key as a PostgreSQL bigint.
The disposable replay allocated actual monitors above 2,147,483,647 and
restored the ordinary local sequence immediately. The high-ID fixture data
remained in the single database throughout both switches.

Pinned GlitchTip retained the monitor configuration in its administration
surface, recorded probes, accepted its original heartbeat URL and exposed
high-ID checks in the dedicated history endpoint. Its public status page
read the existing selections. In the pinned build, REST detail and catalog
responses that attach nested checks use an int4 array and fail for those
identities. Its create can write the row before its response hits that same
limit. The replay records this reference behavior explicitly.

GoodSentry carries the bigint identity through detail, nested and dedicated
history, status page editing and both schedulers. Its high-ID heartbeat and
GET checks and revised status selection were readable through pinned
GlitchTip's supported interfaces after the return. The active worker
continues to use the same advisory key for IDs in the earlier signed
32-bit range. Larger positive monitor IDs use negative keys in PostgreSQL's
single-bigint lock namespace.

The previous revision 6413ac8a98e0ec4ceedd8349a69d874d3493aeea hid the valid high-ID monitor and failed its catalog.
The corrected candidate passed the focused replay and native smoke with local
binary SHA-256 ab897ece2a459a1ff90471e1e6afda8df7e7bce4934e5117009d7dae1af92e92. Standard CI runs the normal Docker build.
