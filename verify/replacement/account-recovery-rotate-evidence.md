# Regenerate backup codes for an enrolled account

Pinned GlitchTip v7.0.0 accepted an authenticated browser POST with an empty body and returned ten newly generated backup codes. The response recorded the set's first view and the account stayed signed in. An account without an enrolled primary factor received 400. An unverified secondary address did not prevent rotation. Pinned sign-in accepted a new code and rejected older generated and migrated entries. [Pinned API schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry `f8411ddb` could read the owner's backup list and returned 403 for rotation. The focused candidate read the set created by GlitchTip and rotated a different owner's migrated enrollment on the same PostgreSQL. The owner, TOTP factor and session remained usable. An overlapping lookup returned one complete set. A new sign-in rejected a former code and accepted one from the replacement set.

GoodSentry locks the account and replaces the recovery row in one transaction. Lookup and consumption use the same lock to observe one complete set. The response uses the owner session and carries a no-store directive. After switching back, GlitchTip read the replacement, kept its first-view timestamp and authenticated the same owner with a code created by GoodSentry.

The focused replay kept one PostgreSQL container and public URL, with candidate image sha256:04d3e73a5eb451ce62dcb84fb10e4a3cb9d2f1a1ecc93d71ec017f1b2fbeff9b. Go tests, Go vet and the native public functional smoke passed.

The [full replacement](replacement.sh) passed with candidate image sha256:f8fdca9ce8893e86706c3d89ffc635841ca1b44638fac5215bdc81f0bbf90452. It verified the no-factor and pending-MFA rotation responses, preserved the established backup-code flows and replayed prior and new SDK records under the original public URL and DSN.
