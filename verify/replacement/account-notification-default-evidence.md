# Read and change the account notification default through REST

Pinned GlitchTip v7.0.0 served GET and PUT for `/api/0/users/{user}/notifications/` with the single `subscribeByDefault` setting. A numeric selector belonging to a different account still selected the caller. A valid account bearer selected its own account ahead of the browser cookie, including with an event-read scope. An unauthenticated request received 401. [Pinned users API](https://gitlab.com/glitchtip/glitchtip/-/blob/v7.0.0/apps/users/api.py) · [Pinned body schema](https://gitlab.com/glitchtip/glitchtip/-/blob/v7.0.0/apps/users/schema.py)

The reference accepted both field spellings, gave the camel-case spelling priority, and accepted boolean representations such as `"YES"` and JSON `0.0`. A valid JSON body with no named preference used true. An empty HTTP body returned 422, malformed JSON returned 400, and an explicit invalid boolean returned a field-level 422.

GoodSentry uses the existing shared account authorization and updates only `users_user.subscribe_by_default`. Both methods read the acting account, and PUT uses origin protection. Revision `778e8177` did not provide the route. The public replay verified bearer precedence, account isolation, profile data, malformed values and the default. GlitchTip and GoodSentry each wrote a setting and read the other service's value with one PostgreSQL database, public URL and SDK DSN.

The focused replacement used candidate digest `sha256:c20894e1d413f4885e1b46fc527b8104891591d64b9e30f8dbbd4c328aa32170`.

Go tests, Go vet, native smoke and the full replacement passed. The full replay used candidate digest `sha256:f8b08eae55877eebbf6fa6196140d16c1932fd87404e6978bb91a85b75b04bda`.
