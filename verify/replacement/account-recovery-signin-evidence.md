# Sign in with an existing backup code

Pinned GlitchTip v7.0.0 accepts recovery codes in its second-factor step. Chromium submitted an eight-digit generated code and a sixteen-character migrated code by keyboard. Incorrect and previously used entries left the account signed out. Each fresh code authenticated the original account, recorded its last use and reduced the remaining count. [Pinned sign-in form](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/login/login-totp/login-totp.component.html)

Baseline GoodSentry `670a429c` authenticated the password stage and displayed the authenticator-app prompt. The candidate offers a backup-code form when the account has existing recovery enrollment. It preserves the password-verified challenge, the attempt budget and the account's accessible projects. Its validation uses the stored format of the pinned default MFA adapter.

The focused replay used one PostgreSQL container and public URL. GoodSentry rejected codes the reference had already used, accepted a fresh code through Chromium with JavaScript disabled and accepted one of two simultaneous submissions of the same available code. For a migrated record it removed the used entry and preserved the remaining ones. After switching back, GlitchTip rejected the codes used by GoodSentry and accepted the unused codes in both formats.

GoodSentry updates the code state and last-use timestamp in one transaction. It reserves browser session capacity before committing that change. Cancellation and expiry prevent session issuance, including when cancellation arrives after the code commit. Unit tests exercised capacity, rollback, cancellation and expiry. Go tests, the Go race check for the portal, Go vet and the native public functional smoke passed.

The focused candidate image was sha256:09df2a3e731cb83f231c582cdd1548a5defaadf6143e7798fefea18768b5821c.

The [full replacement](replacement.sh) passed with candidate image sha256:8bbb65768e0113134b98e78e85f0e01156c23f47caa4a9dcca8045b2f45fed44. GlitchTip and GoodSentry consumed migrated codes for the same account and preserved the remaining count and timestamp. The replay also covered ordinary TOTP sign-in, password-only sign-in and both directions of SDK event persistence under the original public URL and DSN.
