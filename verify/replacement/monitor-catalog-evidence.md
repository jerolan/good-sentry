# List monitors by creation through REST

Pinned GlitchTip v7.0.0 and GoodSentry listed the same organization's
HTTP GET and heartbeat monitors newest-first by default, and also supported
explicit ascending and descending creation order. Two existing monitors shared
a creation timestamp and stayed in ascending ID order within that timestamp.
Both services consumed a continuation produced by the other at the same API
origin. The pinned browser uses newest-first for its initial monitor list.

The replacement kept GET and heartbeat configuration and the last 60 nested
checks through both switches. It read 60 out of 61 heartbeat checks and a real
HTTP check. The collection includes the three GlitchTip check fields.
The detailed and dedicated history routes also include response time.

GoodSentry saved a new heartbeat through the original API and appended a
check-in at its original URL. Returning GlitchTip continued a GoodSentry cursor
and opened the new record on the same PostgreSQL. The replay also checked
organization isolation, numerically addressed organizations and token scope.

The name, project and status sort controls use separate cursor keys and have
their own feature-map work.

The previous revision f6709af7701c8fa9e8740e3360fc0187d1c9f3a4 did not serve the authorized monitor collection.
The corrected candidate passed the focused replay and native smoke with
local binary SHA-256 27be26d61e43bef871479080cb7805ca5ba528b6b60c23cc5573e90e4b0a0ba6. Standard CI runs the normal Docker build.
