# Sign in with an existing WebAuthn security key after a password

Pinned GlitchTip v7.0.0 registered a non-discoverable USB security key with Chromium and required MFA on a new password sign-in for the same owner. The normal options endpoint used the public hostname as RP ID, selected the stored credential and requested preferred user verification. This key returned no user handle in the assertion. Completing the assertion kept the same account and set the key's last-use metadata. [Pinned browser sign-in adapter](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth/authentication.service.ts)

Baseline GoodSentry `2c3f9d55` returned HTTP 401 at the password form for the registered key owner. The candidate starts an expiring server-side challenge after the password. Its WebAuthn library verifies the configured origin and RP, challenge, owner credential, authenticator data and signature. GoodSentry updates count and flags in separate JSON metadata alongside the shared last-use field. The registered public credential retains its original representation.

The focused replay kept one Chromium virtual USB authenticator active as GlitchTip, GoodSentry and GlitchTip alternated on a single PostgreSQL container and URL. GoodSentry refused the private catalog before the second factor, then accepted the same key for the same owner and returned the original key ID and updated last use. GlitchTip accepted that key again after returning. No authentication assertion or key state was exported.

The verified workflow is browser MFA with an existing non-discoverable key. New registrations, backup sign-in without TOTP, mixed factor choices and passwordless sign-in are tracked as separate flows.

The focused replay passed with candidate sha256:3308a6148899ac2819876f9b4ce44d1e04e32d24e0e0cea7c9c51e4e2514655e. Two fresh GoodSentry sign-ins with the original key confirmed that the persisted usage record supports subsequent authentication. Go tests, Go vet and JavaScript and Python syntax checks passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:6d9ceb85eea1b303524435ad3900a0c02bee23ff6dbcf6bf421fee86f11adc2c and kept the same PostgreSQL container, public URL and SDK DSN in both directions.
