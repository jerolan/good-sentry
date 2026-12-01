# Read registered email states on the profile

Chromium on GlitchTip v7.0.0 displayed the primary address, its Unverified label when applicable, and the pending alias. A verified alias appeared without the Unverified label. A different account saw only its own address. A historical account without registered addresses had an empty section. The previous GoodSentry revision `c384d1d9` did not render the email section. [Pinned email view](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/profile/manage-emails/manage-emails.html)

GoodSentry shows Email addresses in Profile with separate Primary and verification labels and an explicit empty state. The portal uses the same bounded address query as REST and the current browser session as its scope. Chromium checked the primary, pending and verified rows, an isolated account, an empty historical account, anonymous denial, and persistence after reload. The layout fit widths of 320, 768, 1024 and 1440 pixels.

The browser replay read the same records on the pinned reference, GoodSentry, and the returning reference using one PostgreSQL container, public URL and SDK DSN. The full HTTP replay checked each rendered address and its flags against REST for two accounts. The screenshot shows only synthetic addresses. Creating or changing an address is a separate flow.

Go tests, native smoke, full HTTP replacement, and the focused Chromium replacement passed. The full candidate image digest was `sha256:e869d3382b124c19009b02788b9e78cb92ab2b7db5649cf1ad3703d45225171b`. The focused Chromium image digest was `sha256:d98444869bdb2d9a896e490f247e7ae8e8b8d63fbc41908b76442aaa3701207a`.
