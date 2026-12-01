# Resume TOTP enrollment with saved backup codes

The pinned GlitchTip v7.0.0 test created a verified account through public interfaces and confirmed a previewed set of ten backup codes. The authenticator catalog contained only the recovery entry. A new password sign-in opened the same account and could resume the first authenticator app setup. [Pinned recovery setup API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/users/api.py#L258)

GoodSentry baseline `878fc1ed` returned HTTP 401 at password sign-in with those same credentials after the first swap. The candidate recognizes the recovery-only state in its existing password and session checks. Enrolling TOTP kept the account, existing recovery record and original backup set. A fresh login then required MFA. The owner signed in using an original backup code.

After switching back, GlitchTip showed TOTP and recovery codes for the same account, rejected the code already used in GoodSentry and accepted another original code. The recovery record retained its creation timestamp and returned the expected remaining set. The focused replay used one PostgreSQL container, public URL and SDK DSN in both directions. The full suite also seeds a recovery-only account through GlitchTip's public interfaces and verifies that GoodSentry signs in the same account and reads the same authenticator metadata.

Focused candidate sha256:48a21dda9df2d704e114c136b5948385a838f62bb23b85e8ea7722d3b83e4935. Go tests, Go vet and the Python syntax check passed.

The native public functional smoke and full replacement suite passed. The full suite used candidate sha256:1f7f79c4e314d41126bc0e9464471f757acde3697ab66dcf932ca482ddfbd15a and preserved the PostgreSQL container, public URL and SDK DSN in both directions.
