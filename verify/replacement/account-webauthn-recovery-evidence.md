# Sign in with a backup code when a security key is the only primary factor

Pinned GlitchTip v7.0.0 registered an ordinary USB security key for a local verified account and provided backup codes. Password sign-in kept the account pending with WebAuthn and recovery available. Confirming a backup code opened the same owner, reduced the available set by one and preserved the registered key and its last-use metadata. [Pinned fallback UI](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/login/login-totp/login-totp.component.html)

Baseline GoodSentry `e8c4dd4d` opened the security-key prompt but offered no backup choice. The candidate switches between the key and backup prompts within the same password-verified challenge. It reuses the existing transactional backup verifier with the current account version and an enrolled primary factor.

The focused replay used one PostgreSQL container and public URL. Chromium switched to backup and back to the key by keyboard, then cancelled while the protected session stayed closed. GoodSentry rejected the code previously consumed by GlitchTip, accepted the next original code and retained the registered key metadata. After the switch back, GlitchTip rejected the code consumed by GoodSentry, accepted another original code and read the expected remaining set for the same account.

The focused replay passed with candidate sha256:aeedd483fcebe90254721e447e6e409d789ed33f6ac2d52c091fdcd1205edb84. Go tests, Go vet and fixture syntax checks passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:ae5c0e06af254a5c80e6fa8128cfd4601625f790964e62ec064ef8221ece9c9d and preserved the same PostgreSQL container, public URL and SDK DSN in both directions.
