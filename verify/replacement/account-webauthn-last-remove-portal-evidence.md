# Remove the final security key from the MFA profile

Pinned GlitchTip v7.0.0 offered a confirmation for the last key on an account without TOTP. Chromium cancelled and confirmed by keyboard. The profile kept the session, cleared the key catalog and backup codes, and returned HTTP 404 for the backup endpoint. [Pinned security keys page](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/webauthn/webauthn.component.html)

Baseline GoodSentry 4b40c6a showed the final key and exposed the REST removal operation but omitted the final-key profile action. The candidate confirms that the owner will sign in with the password and that the removal clears any backup codes. For profile requests the server checks the confirmed final-key state under the same account lock as the removal.

Chromium verified that Escape restored focus and kept the last key and backups. Confirming by keyboard cleared the security key and backup section, preserved both sessions, and allowed a fresh password sign-in. GlitchTip read the empty factor catalog and accepted the original password after returning on the same PostgreSQL and URL.

A separate replay changed the key list through the released owner route while the confirmation was open. The stale dialog got HTTP 409, focused the refresh link and preserved the last key and backups. The refreshed dialog explained the password sign-in and cleanup before confirmation. The two replays passed with candidates sha256:e8f63dcafdcb8f438c77861e1d9347deb600d7219333e5ea99fedb211dc2ce83 and sha256:6b32012e823220fe3dbda3e63c617dad0012d343b7b7adf664d45d56345921bb. Go tests, Go vet, JavaScript syntax and independent source review passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:9293be2061495b408de118812d906cb7f6dc0c68b7e14b8e2d8d91cecc087dea and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
