# Uptime monitor check history

Pinned GlitchTip v7.0.0 created a GET monitor against an HTTP responder bound
to loopback inside its disposable container. Its scheduled worker wrote the
recorded response times. The authenticated history route listed those records,
filtered changed and unchanged checks, and returned cursors in both directions.

GoodSentry read the same PostgreSQL history at the original route and continued
the reference's cursor. It used the existing heartbeat URL to append a check
with no response time, then listed both old and new heartbeat checks. Returning
GlitchTip continued GoodSentry's cursor and read both heartbeat checks on the
original database. The test also compares token scope and organization isolation.

GoodSentry can inspect existing active HTTP checks through this route. Active
probe scheduling, creation and administration remain tracked separately.

The previous revision 971baf60c2d5c31fa89180ec66b60eed69503790 did not serve the authorized history request.
The corrected candidate passed the focused replay and native smoke with
local binary SHA-256 e38eaa174934cb883b088a02745b7874d14f20a4f3e329753185e8611d0b64aa. Standard CI runs the normal Docker build.
