# Make an owned verified email address primary by REST

Pinned GlitchTip v7.0.0 accepted `PUT /api/0/users/{user}/emails/` for the authenticating account's verified address. It returned the promoted address with `isPrimary` and `isVerified` set to true. Unverified, missing and foreign addresses returned 404. Malformed input returned 422. Repeating a valid promotion retained exactly one primary address. The canonical email and account ID stayed fixed, and the original and promoted addresses still worked with the account's password. [Pinned primary-address endpoint](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/users/api.py)

GoodSentry locks the account and eligible target before changing both primary flags in one transaction. The existing PostgreSQL partial unique index still enforces one primary per account. The transaction leaves verification flags and canonical account data intact. An already-primary address produces the same result on retry. The candidate's browser mutations retain origin protection.

The replay promoted one address with GlitchTip and checked it in GoodSentry. GoodSentry accepted concurrent promotions of two verified addresses while preserving a single committed primary, then selected a deterministic final address. GlitchTip read it on return. The replay checked both original and promoted sign-ins, the pending control, foreign-account isolation, repeat and the same PostgreSQL container, public URL and SDK DSN. The pre-change candidate `ea2fad7a` returned 403 on the absent promotion route.

The account profile's Make primary action remains under #14.

Go tests, Go vet, native smoke, focused replacement and the full replacement passed. The full candidate digest was `sha256:532e797d1d25b69d464a1ffdbe361e3ab2175c7e16b144a4525bdb8f21388528` and the focused candidate digest was `sha256:b2ad407c5741c1b9a868714577eb29a1bd7424c263dfddea1bce12399976c35e`.
