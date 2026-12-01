# View existing authenticators in the account profile

Pinned GlitchTip v7.0.0 opened MFA from the Profile menu. Chromium showed an active authenticator app, the backup-code section and two named security keys. One key displayed its prior usage date and the other displayed its unused state. An independent account showed the empty state and the primary-email verification requirement. [Pinned profile route](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/routes.ts) · [Pinned MFA page](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/multi-factor-auth.component.html)

Baseline GoodSentry `201b5c2a` authenticated the owner and returned a Profile page without an MFA navigation link. The candidate adds that link and renders the session owner's existing authenticator metadata. The page shows the recovery-code counts, key names and last-use dates. The email verification link points to the existing primary address controls.

The focused replay enrolled an authenticator and registered the two virtual WebAuthn keys through the pinned public interfaces. Its disposable fixture set an existing key's historical last-used timestamp. Chromium opened the profile by keyboard in both apps, reloaded and compared the metadata before and after viewing it. GoodSentry ran the enrolled case at 1280 pixels and the empty case at 320 pixels without JavaScript. The focused replay kept the same PostgreSQL container and public URL while alternating the apps.

The focused browser candidate was sha256:9568e623b04fc4f3bebb14ead257ae0a6e5df681efa8829390db5ad666fa6559. Go tests, Go vet and the native public functional smoke passed.

The [full replacement](replacement.sh) passed with candidate image sha256:30d5eff9da54b5e90fd36ff426a6bcb641086fb69ebf3222d1247f9426e0f074. It covered the empty profile, the profile with an enrolled app and no recovery row, and the unchanged metadata after opening the page. It also preserved the original public URL, DSN and prior and new SDK records.
