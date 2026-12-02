# Add a hardware security key to a key-only account

Pinned GlitchTip v7.0.0 offered standard registration options to a verified owner with an existing key and no authenticator app. The options excluded the first key. Registration kept both keys, returned false for recovery-code generation and accepted the new key in a fresh session. [Pinned public schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry bdca847 opened the owner with the original key and returned HTTP 409 on the registration options. The candidate uses the same verified-address checks, owner transaction and session handoff for additional and first keys on accounts without TOTP. Accounts with TOTP continue to use the app-bound session version.

The focused Chromium replay preserved the original reference credential in one page and registered a new device in another. GoodSentry kept two existing sessions, the original key and the same backup codes. It accepted each hardware key on a fresh sign-in. GlitchTip read both keys and the same codes after switching back on one PostgreSQL and URL, and accepted the new key for the same account.

The focused replay passed with candidate sha256:23509b83341b2f68910295dd523c08dfd34483492d4a2d58fc109e549bbf9b31. The first-key and TOTP-owner registration regressions passed with candidates sha256:cb5197878a48182d4e5f25c55babeb57f47b3a820bd45464a19cc97139f8d025 and sha256:46fba8584e24c2b4e96a90d2049dc03d51d13d62c84387d8200f05e02fe19b79. Go tests, Go vet and independent source review passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:f2637c28731665a9a58e4001f2f9b7ccbaa0b662c13f25a3b366366a45637420 and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
