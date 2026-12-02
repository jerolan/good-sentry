# Remove selected security keys while keeping the authenticator app

Pinned GlitchTip v7.0.0 removed the selected security key and returned HTTP 200 with a status field. Repeating an unavailable choice returned HTTP 400. A mixed list with one unavailable choice left the other key intact. An empty list returned a required-field error. The last security key could be removed while the app, backup codes and authenticated owner remained. [Pinned public schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry c49cd50 read the catalog after GlitchTip had removed a fixture key, then returned HTTP 403 on the owner removal request. The candidate validates the entire selection against the owner's WebAuthn rows within the account transaction. It removes those rows while TOTP remains enrolled.

The focused Chromium replay created three ordinary keys through the reference on one PostgreSQL and public URL. GlitchTip removed one key and GoodSentry read that change. GoodSentry then removed a different key, preserved the TOTP session and backups, and rejected an already removed choice, a mixed list and an empty list. The retained key opened the same account in GoodSentry and GlitchTip, and both displayed only that key.

The focused replay passed with candidate sha256:a071a7834ca2e0e78c910ea4854452c3066b3206a5d90365406021384b45cba8. Go tests, Go vet and the independent source review passed. The checked scope is public REST removal while the authenticator app remains enrolled.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:051c473453c6064919c50e195adde26e3a5f8d0d388ca6001cac59b1ccb07df3 and kept the same PostgreSQL container, public URL and SDK DSN in both directions.
