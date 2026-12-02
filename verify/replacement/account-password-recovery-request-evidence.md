# Request a password recovery email for a verified account

Pinned GlitchTip v7.0.0 returned the same HTTP 200 document for a known address, an unknown address and an instance with mail disabled. With mail enabled, a normalized known address received one recovery link. An unknown address received an informational notice without a recovery link. Missing or invalid email returned HTTP 400 with the corresponding field code. [Pinned request API](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts#L463)

Baseline GoodSentry 442ce96b returned HTTP 401 for the request. The candidate sends the link to a verified primary address that matches the account email. The public response remains generic for both recognized and unknown addresses. The existing SMTP configuration controls delivery. Address and source limits are independent of sign-in. Secondary and promoted primary addresses remain pending for separate observation.

The focused replay used the same PostgreSQL container and public URL. GoodSentry used the link issued by GlitchTip for one owner. It then sent a link for a second verified owner using the local SMTP receiver and sent a notice without a link to the unknown address. GlitchTip successfully inspected and redeemed the GoodSentry-issued link and reopened that owner with the new password, original identity and verified address.

Go tests, Go vet and independent source review passed.

The final focused candidate image was sha256:09c8b40d57f3b0568de5b4cac5fb48259f7c5939f4992e20eb65ac30c4c56012. With mail disabled, five requests for one address and twenty from one source returned the generic success response. The next request at each limit returned HTTP 429. Recovery requests left fresh sign-in working, and a local SMTP recipient rejection preserved the same anonymous response. The signup-confirmation SMTP regression passed on candidate image sha256:8eea76ea92fe74961c0d3f920140e14d2403cac81677907c36e5ba3a1e975daa. The native candidate smoke also passed. Full CI exercises candidate-to-GlitchTip link delivery and redemption during the same PostgreSQL, public URL, and SDK DSN replay.

The first full CI run delivered and redeemed the candidate-issued link, then reached GlitchTip's shared test-source limit on the final sign-in. The replay now waits out the pinned one-minute sign-in window if that request gets HTTP 429, then requires HTTP 200 and the original account ID on one retry. Product and reference rate limits remain enabled.
