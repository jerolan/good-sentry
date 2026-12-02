# Deliver an organization invitation to an existing account

Pinned GlitchTip v7.0.0 returned HTTP 201 for a requested invitation, delivered a link to the intended account, and kept the same membership, role and team through acceptance. The optional verified-inviter setting returned HTTP 403 for a manager with no verified address in an email-enabled installation. [Pinned invitation mail](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/email.py#L71)

The baseline returned HTTP 503 for the requested-mail branch with a relay. The candidate commits the pending membership and team links before sending with the existing relay. A refusal leaves HTTP 201, the pending membership, and the copyable link available. Explicit copy leaves the relay inbox unchanged. The issued link remains readable by the intended account on the pinned application. The candidate checks `EMAIL_INVITE_REQUIRE_VERIFICATION` when SMTP is configured.

All mail and signing proof uses disposable local fixtures. The pilot deployment retains its current configuration, and the release check uses read-only health probes.

Focused image sha256:499fb3a342ec4687fc4a55026001497f46ef832a629d80bdd36e5445a245e411 accepted a GlitchTip-mailed link and sent one local SMTP message to the second intended account. An unverified inviter received HTTP 403 with the setting enabled. A rejected recipient retained the pending copy link, and explicit copy left the inbox unchanged. The pinned application accepted the GoodSentry-mailed link on return and retained both original memberships, roles and teams. The disabled-mail copy regression passed with verifier enabled on image sha256:964e8e601148c8b614e6862348e27bf35a099262e5b093a8821c5661b37b4801.

Full local image sha256:f22cc1ae2cf1a58a5c397c756b5be2fbf5f24400cc8b06ce7ae2415addacf5d0 preserved one PostgreSQL container, public URL and SDK DSN. It sent one local message and the returning GlitchTip accepted both the copied and mailed links. Native smoke, Go tests, Go vet, and independent review passed.
