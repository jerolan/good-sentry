# Sign in with a registered resident passkey

Pinned GlitchTip v7.0.0 issued public discoverable WebAuthn options without an account identifier or an allow list. The browser sent the user handle and signed assertion. GlitchTip returned an authenticated owner session with a single passwordless WebAuthn method. [Pinned sign-in contract](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts)

Baseline GoodSentry 992b984 had no anonymous options at the direct sign-in route. The candidate bounds each ceremony to the browser, validates the configured origin and RP, and verifies the assertion against an owned registered resident credential. The options request preferred user verification as observed in the pinned reference. GoodSentry requires the signed assertion to report user verification before issuing the session. The checked account has verified email.

Chromium kept the reference-authored resident key across the switch. GoodSentry left the account private before completing the assertion, then issued the same owner's authenticated browser session and returned the pinned passwordless method metadata. TOTP and the backup set remained active. Returning to GlitchTip on the same PostgreSQL and public URL, the same passkey opened the same account and GlitchTip read the recorded use.

The focused replay passed with candidate sha256:efe32ffeadca2f25e59b2fb56065ef5d718a65c2b45540d631c10f6339c5ac44. The ordinary mixed-factor sign-in regression passed with candidate sha256:ca893a56cc7e9c68a71d702c526f91649b051ecbf4e7d5fa8c2f97661f475fc8. Go tests, Go vet and independent source review passed. A dedicated test covered single claim, cancellation on replacement and session issuance.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:aa3215266bd4365cbbc21215dafd22b5cca8db34501f42328e9b29ab1334350e and maintained the same PostgreSQL container, public URL and SDK DSN in both directions.
