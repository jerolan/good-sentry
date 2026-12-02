# Remove one security key from the MFA profile

Pinned GlitchTip v7.0.0 offered a confirmation for the selected named key. Chromium cancelled it with Escape, then confirmed by keyboard. The profile displayed the other key and kept the owner session, the app and backup codes. [Pinned security keys page](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/webauthn/webauthn.component.html)

Baseline GoodSentry fbc74c4 displayed existing key labels and had the REST operation, while the profile omitted the removal button. The candidate submits the selected key from its own confirmation, then refreshes the profile. The focused replay checked the exact script bytes against the page's integrity attribute and content security policy.

Chromium verified that Escape preserved both keys and returned focus. Confirmation removed the named key and kept the owner session, application, backup codes, other key and enrollment action. The same remaining key signed in on GoodSentry and GlitchTip over one PostgreSQL and public URL.

A second replay removed the authenticator app through the already released REST operation while the key confirmation remained open. The resulting 409 focused Refresh security keys and preserved both keys and the existing backups. After the refresh, the profile reflected the current sign-in methods. The normal and stale replays passed with candidates sha256:5b1db5ef8e19e539f70d72ecb51c71859f56ae7a9c2861cdf5517b83b86cb147 and sha256:4b3eac7d7ffee29d92eebeaff670a931c9d524d71fcc4ab140f93b446fbf840a. Go tests, Go vet, JavaScript syntax and independent source review passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:cd72863cebdd1895fe32c34cf8a76115ee073f19c82a8da74ba89116cfb01cef and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
