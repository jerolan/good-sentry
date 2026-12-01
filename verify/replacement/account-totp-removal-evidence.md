# Remove the last authenticator app by REST

Pinned GlitchTip v7.0.0 returned `{"status":200}` on removal and on a repeat. Removing the last TOTP cleared its dependent backup set, kept two authenticated owner sessions and returned a new login to password-only. In the pinned default setup, the fixture observed no deactivation email. [Pinned authenticator API](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/multi-factor-auth.service.ts#L195)

Baseline GoodSentry `f616deae` opened the existing owner sessions but returned HTTP 403 for DELETE. The candidate revalidates the browser account, removes the last TOTP and its backup codes in a single transaction, and advances existing authenticated sessions to the current password-only account state. Deleting an absent TOTP is a no-op. Accounts with another registered principal factor are pending separate verification and support.

The focused replay created two ordinary accounts in GlitchTip and removed the last factor for one. GoodSentry reopened that account with just its password. On the other account, GoodSentry accepted an authenticator app and a backup code in separate sessions, removed the last factor, returned success on repeat, preserved both sessions and accepted a new password-only sign-in. After the switch back, GlitchTip reopened both owners by password and read the empty catalogs. The PostgreSQL container, public URL and SDK DSN were the same across the replay.

The durable regression asserts that a pending MFA challenge cannot remove a factor and that removal of an absent TOTP preserves a staged backup set.

The focused replay passed with candidate sha256:acf2f1e23a33e9ea44004de89c9e27aa3a6e7cf120f7960dd103e83743829b1a. Go tests, Go vet and the Python syntax check passed.

Native public functional smoke and full replacement passed. The full suite used candidate sha256:b6a529b7cd3b567987a483211cd6a95141b52ee5356eaa4e907f1910f7d7ad45 and kept one PostgreSQL container, public URL and unchanged SDK DSN in both directions.
