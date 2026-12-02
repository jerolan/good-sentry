# Remove the authenticator app from the profile while keeping a security key

Pinned GlitchTip v7.0.0 opened the app removal confirmation for an account with a security key. Chromium cancelled by keyboard without changing the catalog. Confirmation removed the app, kept the key visible, left the backup set intact and kept the existing owner sessions open. A fresh login still needed a remaining factor. [Pinned profile confirmation](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/totp/totp.component.ts)

Baseline GoodSentry `4ea80f64` supported the owner operation over REST and hid the profile action when a key was registered. The candidate opens the existing dialog and describes the retained sign-in methods for this account. It uses the existing authenticated removal operation and returns to the updated profile.

The focused Chromium replay verified the preserved-factor description, Escape and restored focus, confirmation, empty app state and the visible original key. Both existing owner sessions and the backup set remained intact. The same Chromium key opened a new GoodSentry session and a new GlitchTip session after switching back on the same PostgreSQL and public URL.

The focused Chromium replay passed with candidate sha256:bdb07be4b93a63fe5a00aa5c47e12dc7119aaa4e557f2118e7b7e261a19c3c2f. Go tests, Go vet and JavaScript syntax passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:bee14d6cea6c0cdfe86f00e01cbe37c86a0069fea78bfc3f756c9b95d5bdb1f7 and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
