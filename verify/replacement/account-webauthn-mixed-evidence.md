# Choose an enrolled app or security key at sign-in

Pinned GlitchTip v7.0.0 listed the app, security key and backups after validating the password for a mixed account. The local owner completed two fresh sessions with the app and key respectively. Both sessions read the same owner and authenticator catalog. [Pinned method selection](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/login/login.service.ts)

Baseline GoodSentry `80a3ef05` opened the app challenge for this account, with the backup alternative, and omitted the registered key. The candidate offers the key first, with links to the enrolled app and backup choices. Switching methods preserves the same pending challenge and continues to require a valid factor before opening the owner session.

The focused replay kept the same Chromium virtual key, PostgreSQL container and public URL. The owner used the keyboard to move from key to app, back to key and back to app. A new session completed TOTP, and a separate new session completed WebAuthn with the original key. Both opened the same owner and catalog. GlitchTip accepted the same key on return and continued to read its metadata.

The focused Chromium replay passed with candidate sha256:eb8f1fde61cf818e7f81c9e01cf94baf372a9a87ab33eba8e783ae513a03f465. Go tests and Go vet passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:4fcea1d6eca84669fd82d81cb7db43357a10f9ff9f1b03fd79b338a433cea34b and retained the PostgreSQL container, public URL and SDK DSN in both directions.
