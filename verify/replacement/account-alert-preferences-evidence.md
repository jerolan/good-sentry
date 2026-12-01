# List an account's explicit project alert preferences

Pinned GlitchTip v7.0.0 returned a JSON map from project ID to explicit status. On used 1, Off used 0, and a project that inherited the account default had no key. Changing the account default preserved the explicit map. An account could use its own numeric ID or `me`. A different numeric account returned 404. A valid bearer selected its account ahead of the browser cookie. [Pinned project alert preference API](https://gitlab.com/glitchtip/glitchtip/-/blob/v7.0.0/apps/projects/api.py)

GoodSentry reads the account's existing rows from `projects_userprojectalert` through the shared account authorization rules. The response contains only the authenticating account's overrides. An empty account returns an empty object. Revision `65cc4e4e` rejected the missing route with 401.

The reference wrote On and Off on ordinary member projects. GoodSentry read both existing values, omitted the inherited preference, and returned an empty map for a separate account. The return to GlitchTip preserved the settings over the same PostgreSQL database, public URL and SDK DSN. The focused replay also checked browser and bearer precedence, signed-out access, invalid selectors and cross-account isolation.

The focused replacement used candidate digest `sha256:1f73decd190f645b1e22fa63690ac7f7a38e98218dd431f5f764755a88398f01`.

Go tests, Go vet, native smoke and the full replacement passed. The full replay used candidate digest `sha256:57a98c0964eee972cd92fb1f905d014fa321229e19e616f279ff8aba9503c27f`.
