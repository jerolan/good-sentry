# Find and copy an account API token in the portal

On pinned GlitchTip v7.0.0, Chromium opened the profile token list and displayed the owner's label and scopes. Pressing Enter on the copy control placed the exact token on the clipboard. A separate signed-in account saw the empty state. The previous GoodSentry build at `95446964` had no token navigation entry for a signed-in account. [Pinned profile routes](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/profile/routes.ts) · [Pinned copying component](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/shared/copy-input/copy-input.component.html)

GoodSentry lists token labels and scopes under API tokens. Opening a row loads only that token from the owner's account. The value page uses `Cache-Control: no-store` and restricts scripts to the integrity-pinned copy asset. The Copy token button supports the keyboard, reports success, and falls back to selecting the value when browser clipboard access is unavailable.

Chromium checked account navigation, labels, scopes, forward and reverse pagination, the isolated empty state, direct access returning 404 for a different account, and denial after sign-out. It compared the copied token by SHA-256 against the reference value. The catalog fit viewports at 320, 768, 1024, and 1440 pixels, and the value page fit at 320 pixels. The screenshot records the catalog with fixture labels and scopes. It contains no token values.

Both browser implementations used the same PostgreSQL container, public URL and SDK DSN during the switch. The focused candidate image digest was `sha256:9b8ebcee73ba79335b5e26c8ce7167f572a4028e6e5a19d15fb215fbab70a172`.

Native smoke and the full replacement replay passed. The full candidate image digest was `sha256:c915bb256a7687270c7c760c1c100a269537bec879311fa3aad888e6f7510f21`.
