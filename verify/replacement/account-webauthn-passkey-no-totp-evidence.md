# Enroll a resident passkey for an account without TOTP

Pinned GlitchTip v7.0.0 returned resident options for verified password-only and key-only owners. The first enrollment generated ten backup codes. Adding a resident credential to a key-only account returned the existing key in the exclusion list and preserved its backup set. Both newly enrolled keys opened a direct session. [Pinned public schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry 46c5148 returned HTTP 409 in both cases. The candidate opens the resident enrollment ceremony to the same verified owners as standard key registration. It uses the existing owner and verified-address locks, first-key backup generation, session-version handoff, and resident credential validation.

The Chromium replays switched from GlitchTip to GoodSentry and back over one PostgreSQL and one public URL. For the password-only owner, GoodSentry enrolled the first resident key, kept both active sessions, and generated the backup set. For the key-only owner, the first hardware key was excluded during enrollment and remained usable with the same backups after the new key was added. Both newly enrolled passkeys opened the same account directly in GoodSentry and GlitchTip.

The first-key replay used candidate sha256:ba2caa720cc063ea730b17267ea0eec880ffd8f396b1598a93b720032c3df385. The additional-key replay used candidate sha256:85d5e45e759f16a46dee23972e975358d7b1d68863247c9841e64c3ed42082d7. Go tests, Go vet and independent source review passed.

The app-enabled resident enrollment regression passed with candidate sha256:bd1d9bc87e2b6965842bb1fd1ddcbdaffa41f7329a5f618831ea9ae71a6f8059. GlitchTip read the new key, used it for password sign-in with a second factor, and opened the owner directly with the passkey.

Native public functional smoke passed. The full replacement replay passed with candidate sha256:501696d2606a2444e9d5d544d9ab1713db48a28f2a6153e468d43a9dbb7de33e. It retained the same PostgreSQL container, public URL and SDK DSN in both directions.
