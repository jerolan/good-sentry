# Confirm a received secondary email link in the browser

On pinned GlitchTip v7.0.0, opening the delivered `/profile/confirm-email/{key}/` while signed out sent Chromium to sign-in. Sign-in resumed the link automatically, submitted one successful verification request and returned to the profile. A signed-in browser also submitted confirmation when it opened the link. A consumed or invalid link returned to the profile with an error. The primary address remained unchanged. [Pinned frontend](https://gitlab.com/glitchtip/glitchtip-frontend/-/tree/v7.0.0) · [Pinned confirmation link setting](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/settings.py)

GoodSentry serves the same incoming link. It carries a pending key through sign-in in a ten-minute HttpOnly cookie scoped to the confirmation route. The sign-in URL and form carry only the fixed continuation marker. The resumed page submits an origin-protected form and verifies a current session in the same SQL statement that applies the change. A keyboard-operable button also submits the form with JavaScript disabled. The profile reports success, an invalid or expired link, or an address already verified by another account.

The public-route replay checked that opening a link and failing sign-in leave the address unverified. It exercised a session ending before the form submission, sign-in resuming the same link again, cross-origin denial, successful verification, reuse, and the separate read after switching back to GlitchTip. The pre-change focused test on `8c996ff8` returned 401 before sign-in. The first continuation implementation lost the link when a session ended before confirmation, and the new regression test reproduced that loss before the fix.

This flow uses an existing delivered secondary link and the same shared signing configuration as [the REST implementation](account-email-verification-evidence.md). Account creation, primary address confirmation and outbound mail delivery remain tracked under #14.

The real Chromium replacement exercised keyboard sign-in and automatic continuation in both services. It confirmed one address with each browser application and a third through GoodSentry's form with JavaScript disabled. It checked the cookie scope and cleanup, the absence of the key from sign-in, refusal of a used link, and the profile layout from 320 to 1440 pixels. GlitchTip read the resulting verified addresses when it resumed. The three replacement passes preserved one PostgreSQL container, public URL and SDK DSN.

Go tests, Go vet, native smoke, focused HTTP, Chromium, and the full replacement suite passed.

The full candidate digest was `sha256:0fd0a6ffa61335c0d3de9fd5a67b90a85dbf30b341374350a314bec27a2ee77f` and the Chromium candidate digest was `sha256:9cd3508fc7862b1c95ffee87607c4bc8ad73265ac42d6b55a4022d8cf7b335c3`.
