# Remove one security key and keep the other for a key-only account

Pinned GlitchTip v7.0.0 removed the selected key from an authenticated account with two keys and recovery codes after the authenticator app was removed. The existing session, the other key and the same backup set remained available. [Pinned public schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry 692f95b read both existing keys from shared PostgreSQL, opened the owner with the retained key and returned HTTP 409 on the selected owner removal. The candidate validates the choice under the shared account lock. When the account has keys and no app, the transaction derives the session version from the remaining keys, and the portal applies it to the active sessions after commit.

GlitchTip removed the first key and the app before switching to GoodSentry. Chromium opened two independently authenticated GoodSentry sessions using the retained key. GoodSentry removed the second key, kept both sessions and the same recovery codes, and returned the retained key. Rejected absent, mixed and empty selections left the remaining key intact. A fresh sign-in with that key passed in GoodSentry and passed again with GlitchTip after the return to the same PostgreSQL and URL.

The focused replay passed with candidate sha256:93ed51e132e3d67a7d18ec2331ad8145389a9c29805e3999e5191ec9b5a32065. Go tests, Go vet and independent source review passed. The verified scope covers selected REST removal when at least one security key remains.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:27edc9f002a51d6e0ce7e89ef869b5dbae5ddf58d46e19000c1e10a504c58318 and kept the same PostgreSQL container, public URL and SDK DSN in both directions.
