# Remove an account's secondary email address from its profile

GlitchTip v7.0.0 offered an Actions menu on each secondary address. Remove opened a dialog that named the address and offered Cancel and Remove. With Chromium, canceling left the address visible and sent no DELETE. Confirming sent one successful DELETE, removed the selected row and preserved the primary and the other secondary address after reload. The separate account still saw only its own addresses. [Pinned frontend](https://gitlab.com/glitchtip/glitchtip-frontend/-/tree/v7.0.0) · [Pinned account email API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/users/api.py)

GoodSentry's profile uses a keyboard-operable Actions disclosure and a server-rendered confirmation panel named for the selected address. Cancel returns to the email list. Confirm uses the same owner-scoped PostgreSQL deletion as REST. Neither the review nor cancellation removes a row. The public-flow test checks the actual profile and form routes, stale submissions, primary and foreign addresses, anonymous and operator credentials, and a cross-origin request. It also checks that the control address and other account remain intact.

The pre-change focused replay reached the pinned reference and then failed on GoodSentry `4c74b3aa` when it could not find the selected secondary address's Actions control. No shared schema or native storage migration was added.

The focused browser replay used one unchanged PostgreSQL container, public URL and SDK DSN. Chromium removed a pending alias through GlitchTip, then removed a verified alias through GoodSentry. On return GlitchTip read both removals. The primary, control alias, control confirmation and other account survived. Chromium checked keyboard activation, initial Cancel focus, no removal during review or cancellation, persistence after reload and layout at 320, 768, 1024 and 1440 pixels.

Go tests, Go vet, native smoke and focused HTTP replacement passed. The first full replay encountered a temporary DNS failure while downloading the pinned browser SDK. The unchanged retry passed. The first CI run then hit GlitchTip's login rate limit when the issue assignment fixture requested the same authenticated account ID again. The replacement suite now reuses the ID from its initial login and reads the profile email list on return with an existing scoped token. GlitchTip's rate limit remains enabled.

The full candidate digest was `sha256:bc944ce8a39f111d90adb0dd016457da2e1f61776748513a8d617e9495ffa68c` and the Chromium replay candidate digest was `sha256:88a02af240c8ec401f42e1ecc03a9dbefaef96c5c10e9790e6ec49fe38b932b5`.

After consolidating the fixture authentication, the focused and full same-database replays passed again. The full replay used `sha256:1fcdf0dd24e3456ebd07874c5aa3d791ef1d3c2450713589190eb2bb9cdc31e7`.
