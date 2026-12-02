# Register the first hardware security key for a password-only account

Pinned GlitchTip v7.0.0 issued standard WebAuthn options and registered a hardware key for a verified owner without TOTP. It generated backup codes, kept the authenticated session and required the new key or a backup code after the next password sign-in. [Pinned public schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry 85799c0 authenticated the same verified owner and returned HTTP 409 for the first-key options. The candidate uses the existing standard registration ceremony. The transaction locks the owner and existing addresses before checking verification, stores the first key and generates backup codes when needed. After commit it transfers active sessions to the security-key session version.

Chromium opened two independent password sessions on GoodSentry, registered the first key and verified both existing sessions and ten backup codes. A fresh password sign-in required MFA and accepted the new key. After switching back on the same PostgreSQL and public URL, GlitchTip opened the same owner with that key and read the exact backup-code set.

The exact focused replay passed with candidate sha256:cc2cc3fbb7aada2a661c684b11e452ff364c1b7f0199eefafb649874e3dad560. The existing TOTP-owner registration replay also passed with candidate sha256:88a329487fb0bbf5dd1c635e3b5eb4142047d79d8c7e934400c3c248c63964b5. Go tests, Go vet and the independent source review passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:4211a40ea9a07b785ec37f4d545bb8623485fd6b5138ff9ee02e8004e25954a7 and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
