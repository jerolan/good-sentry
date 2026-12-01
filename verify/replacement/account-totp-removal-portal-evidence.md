# Remove the last authenticator app from the MFA profile

Pinned GlitchTip v7.0.0 opened a confirmation after the owner chose Turn off. Chromium cancelled it by keyboard and observed the same factors. Confirming cleared the catalog, returned the setup action and kept the owner signed in. [Pinned profile controls](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/totp/totp.component.ts)

Baseline GoodSentry `b5b742f4` let the enrolled owner reach the profile but offered no removal action. The candidate uses a named native dialog with the signed-in owner's existing authenticated removal API. The dialog gives Cancel initial focus and restores focus to the profile action on dismissal. It states the effect on sign-in and backup codes. The last-app action remains limited to the single-factor workflow.

Chromium checked the dialog at 320, 768, 1024 and 1440 pixels, Escape cancellation without a DELETE request and retry after a simulated request failure. The successful confirmation displayed the profile's empty app state, cleared the factor catalog and preserved the owner session. After switching back to GlitchTip on the same PostgreSQL, public URL and SDK DSN, the same owner signed in by password and read the empty catalog.

Focused Chromium candidate sha256:e8c70ae466d1ed769a2dfbff066a55c1630d4f001e5fcd0369830e582fb8d6c7. JavaScript syntax, Python syntax, Go tests and Go vet passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:7bb253cf462b1d338736a606dbf5f6caba8caaa5ed3fddf424c455b6f4d6f59c and preserved the same PostgreSQL container, public URL and SDK DSN in both directions.
