# Change an existing password from the profile

Pinned GlitchTip v7.0.0 used labelled fields for the current password, new password and confirmation. Chromium verified that mismatched confirmation stopped submission, an incorrect current password raised a field error, and Enter saved a valid change and cleared all fields. A fresh sign-in used the new credential for the same account. [Pinned password form](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/profile/change-password/change-password.component.html)

GoodSentry exposes a keyboard-operable profile form for accounts with an existing password. The form validates confirmation on the server and displays associated field errors. Responses render empty inputs and keep submitted credentials out of the page. The same [guarded account password operation](account-password-change-evidence.md) applies the password policy, account lookup and hash update and rotates the browser session. After a committed change with concurrent sign-out, the login page prompts the user to sign in with the new password.

GoodSentry revision `7bc1f7a2` did not offer the form. The Chromium replay used real browser sign-in and profile changes in both applications, reused the same PostgreSQL, URL and SDK DSN, and confirmed that GlitchTip accepted the GoodSentry-written credential on return. GoodSentry's form worked with JavaScript disabled at 320, 768, 1024 and 1440 pixels. The independent session ended and the account API token and profile remained intact.

The full public-route proof checks form confirmation, invalid current password, origin protection, entry without an account browser session, and successful redirect with a cleared form. The focused REST regression verifies that both entry points share session rotation, policy and the committed result during a concurrent logout.

The Chromium replacement used candidate digest `sha256:0de6842535ada5c96987557c9012373765fd61dbb8a21011e4c2f80619c67916`. The focused REST regression used `sha256:430cbdb911140e05bb9d9f83fdd6b7a9fb06719ba7384a67b2c80a69737ce15f`.

Go tests, Go vet, native smoke and the full replacement passed. The full replay used candidate digest `sha256:94ea58b6a9593da5c49cf7006835f95cf7ecf267775a10641dd55b8b6af01910`.
