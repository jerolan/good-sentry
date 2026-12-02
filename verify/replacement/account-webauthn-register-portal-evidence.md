# Add a security key from the MFA profile

Pinned GlitchTip v7.0.0 started the browser ceremony from Add security key, prompted for a name after the browser returned the key and displayed the named key after registration. Chromium completed both actions by keyboard and verified the unchanged app and backup codes. [Pinned enrollment screen](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/webauthn/webauthn.component.html)

Baseline GoodSentry 93d0937 signed in the same TOTP owner and served the MFA profile without an Add security key action. The candidate uses the existing owner registration API from the profile. The script hash matches both the rendered integrity attribute and the profile's content security policy. [WebAuthn browser registration options](https://www.w3.org/TR/webauthn-3/#sctn-parseCreationOptionsFromJSON)

Chromium verified keyboard activation, focus on the name field, the persisted key label, the active account, the unchanged app and the existing backup codes. After successful registration in GoodSentry, the same USB fixture authenticated the same owner first in GoodSentry and then in GlitchTip. Both services used the same database and public URL.

The second replay dropped a successful save response locally after the real server committed the registration. The browser moved focus to Refresh security keys and recovered the one saved key. The ordinary and lost-response replays passed with candidates sha256:3408c6effb6b8ce03f04532c7ce2f017b1646e8c10b2f0946235b14b111ee3cb and sha256:ff3a268a90149b5371c0b0528276ae5247e7d290ccf5896373d98e76ea18101a. Go tests, Go vet and JavaScript syntax checks passed.

Native public functional smoke and the full replacement suite passed. The full replay used candidate sha256:48fcd5923f5422295f82147b6616ae68e28ea71d70350892314f61cf73e48703 and kept the same PostgreSQL container, public URL and SDK DSN in both directions.
