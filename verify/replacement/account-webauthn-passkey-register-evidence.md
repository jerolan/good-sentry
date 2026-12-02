# Enroll a resident passkey for an account with TOTP

Pinned GlitchTip v7.0.0 requested resident credentials and user verification whenever the options query included passwordless, including when it was supplied as false. Chromium completed that ceremony and reported discoverability through credProps. GlitchTip marked the saved credential as a passkey and preserved the TOTP app, backup codes and existing session. [Pinned public schema](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry 6d4494f returned ordinary options for passwordless=false. The candidate distinguishes the variants by presence. It requests a resident credential and uses the existing WebAuthn library to require user verification during validation. The public passkey marker reflects the browser's discoverability result.

Chromium verified both option variants, registered an actual resident key, and read the same session and recovery codes. GoodSentry accepted the key after the password. After switching back on one PostgreSQL and public URL, GlitchTip displayed the same key and accepted it both after the password and in its direct passkey flow.

The focused replay passed with candidate sha256:d28522ba0b661357f2e0f6ad5dd69d95fe65930fb314b5d0eaca2f5a772435c4. The ordinary hardware registration regression passed with candidate sha256:ce6a7ef69a923b69a0de76f0dff925e0c21d094bcc9946a8e039b2e23078621d. Go tests, Go vet and independent source review passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:25c17ec967faf5310eed2bcf4051f0d3c030bef51a08c783de69ad2769d9d1aa and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
