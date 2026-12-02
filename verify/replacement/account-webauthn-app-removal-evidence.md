# Remove TOTP by REST while keeping a registered security key

Pinned GlitchTip v7.0.0 let a mixed account remove its authenticator app and retained the registered security key, backup set and two existing owner sessions. A fresh password sign-in still required one of the remaining methods. [Pinned TOTP removal operation](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/multi-factor-auth.service.ts#L195)

Baseline GoodSentry `4fa6fe15` opened separate app and security-key sessions, then returned 409 for TOTP removal. The candidate uses the existing authenticated account lock and session handoff. When an enrolled key remains, the transaction removes only TOTP and binds the existing sessions to the same key-based account version that a new sign-in uses. Removal of the last primary factor still clears its dependent backups.

The focused Chromium replay kept one PostgreSQL container, public URL and virtual security key. Both already-authenticated GoodSentry sessions stayed open and read the same key metadata and original unused backup set after removal. A fresh owner sign-in required and accepted the existing key. On return, GlitchTip accepted the same physical fixture and listed only the key and backups after the password step.

The focused replay passed with candidate sha256:b7b3f2ec84cb455a906901b25b1fa8fefe2b7f1f967aa92e016a49ffb8d3889b. Go tests and Go vet passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:cacb786532a8bcc30fe1ed30683e36b2cd395b532ab3c0e828a7fea20a739d6f and preserved the same PostgreSQL container, public URL and SDK DSN in both directions.
