# Remove one of multiple security keys from the profile without TOTP

Pinned GlitchTip v7.0.0 allowed an owner without the authenticator app to cancel and confirm removal of one of two keys from the MFA profile. Chromium verified the other key, the existing session and the original backup codes. [Pinned security keys page](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/webauthn/webauthn.component.html)

Baseline GoodSentry 509091d showed the two keys but omitted the removal action on this profile. The candidate uses the existing confirmation and REST operation, and explains that the other key and available backup codes can be used at the next sign-in. The profile's policy permits both the key removal script and the existing authenticator app setup script using their integrity hashes.

Chromium verified the app setup button, the scoped script hashes, Escape and restored focus, and confirmation of just the chosen key. Two previously authenticated sessions and the original backup codes remained active. A fresh sign-in accepted the retained key in GoodSentry and GlitchTip after alternating on the same PostgreSQL and URL.

The focused replay passed with candidate sha256:5bfa9f05c70e77459144bee53517adf6f9a538fc1258655207f43a2ceec82324. Go tests, Go vet and independent source review passed. This scope covers the profile confirmation when another security key remains.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:c42318c6c2065ac8929a4fcb40f838f823040e29d20939f7b3a7276848baee78 and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
