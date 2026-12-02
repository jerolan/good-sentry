# Remove the final security key and return to password sign-in

Pinned GlitchTip v7.0.0 removed the final key for a signed-in owner who had already removed the authenticator app. The catalog became empty, access to backup codes returned HTTP 404 and the current session remained active. The original password authenticated the same account in a fresh session. [Pinned public schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry 83c195b authenticated the owner with the remaining security key and refused the final removal with HTTP 409. The candidate removes the final selected key and backup codes in the same account transaction. It moves the existing sessions to the password version after commit. When an app or another key stays enrolled, the existing factor and backup behavior applies.

The focused Chromium replay used the same PostgreSQL and public URL. GlitchTip removed other keys and the app, and GoodSentry read the remaining key and backups. GoodSentry opened two independent sessions with the remaining key, removed it, returned the pinned unavailable-choice response on retry and kept both sessions. The catalog and backup endpoint reflected removal. A fresh password sign-in worked in GoodSentry and in GlitchTip after the switch back.

The focused replay passed with candidate sha256:dd5c20be4c76bbed3d38dde1fcd000ff2baf965f18e489b6ef054b9f3e87a9cf. Go tests, Go vet and independent source review passed. The verified scope is the public REST removal operation.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:9b61691fcedb9025de31a0a8233b8ee3de9e0f6ca237c78c633f46277bf0f0cb and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
