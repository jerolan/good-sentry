# Resend confirmation for a secondary email by REST

Pinned GlitchTip v7.0.0 returned an empty 204 for `POST /api/0/users/{user}/emails/confirm/` with an owned secondary email. It sent a usable renewed confirmation and left the address pending until redemption. A valid numeric selector that named another account still looked up the caller's address. A foreign or missing address returned 404, and invalid input returned 422. The reference also sent a message for an already verified secondary address. That link cannot confirm the same row again. [Pinned resend endpoint](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/users/api.py)

GoodSentry's resend reads only the authenticating account's matching secondary address. It uses the same signing and SMTP path as [initial delivery](account-email-addition-evidence.md). Mail-disabled mode returns 204 without delivery, and an SMTP rejection returns 500. These outcomes leave the address list intact. Candidate browser mutations use the existing origin check. The reference returned 403 without a CSRF token, while GoodSentry returned 401 for an anonymous request.

The replacement uses one PostgreSQL container, public URL and SDK DSN. GlitchTip resends the first link and GoodSentry redeems it. GoodSentry resends a second through the disposable relay and GlitchTip redeems it when it resumes. The test also checks verified-address delivery and rejected redemption, no delivery on denied requests, SMTP failure, and the independent account. The pre-change candidate `b519d549` returned 403 instead of 404 for a signed-in request on the new resend route.

The resend button in the profile, primary-address resend, and primary-address confirmation remain separate flows under #14.

Go tests, Go vet, native smoke, and all three replacement runs passed. The full candidate digest was `sha256:42272fe1af3c65e24271da2c9a7b15bff788bb4cae98d382f58e4022f62cbcd6`. The focused configured and disabled digests were `sha256:e1108b0d8e77f47d0d1840ba4e785909277e9735949ab10fa14d2e269e3997ab` and `sha256:13cce47049be8bd1878dee22a5b45b6072283c94f4bb2ebf4db98701d6fca5ee`.
