# Complete a password reset in the browser from an existing link

Chromium opened a link delivered by pinned GlitchTip v7.0.0, observed focus in the new password field and confirmed that mismatched passwords prevented submission. Corrected keyboard input changed the password and returned to sign-in. A used link kept the form and produced a visible error after submission. A fresh login with the new password reopened the original account. [Pinned browser recovery](https://gitlab.com/glitchtip/glitchtip-frontend/-/tree/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/reset-password/set-new-password)

Baseline GoodSentry e05e5d65 returned HTTP 401 when Chromium opened the delivered link. The candidate serves the matching incoming route and uses the same reset operation as its REST API. The form keeps its action on a fixed path and sends the link key in the request body. Validation clears both password fields and associates field errors with the corresponding controls.

On one PostgreSQL container and public URL, GoodSentry opened a link issued by GlitchTip, kept the original session usable after a mismatch, and returned to fresh sign-in after the successful change. The original session then lost access. GoodSentry displayed a readable used-link error. When GlitchTip resumed, it rejected that link and reopened the same owner with the replacement password and original verified address.

Focused Chromium replacement passed with candidate sha256:26a8f0d470fdbebd0be4ebf593c6119cae03196666ac381e1b315253cdffd681. Go tests, Go vet and independent source review passed.

The REST regression passed with candidate sha256:21d7ea9a55479723d6973c3bbe4aac4130f202f8c15a08b4dde03688949d1fec and verified one successful change when two valid submissions arrived together. Native public functional smoke passed. The full replacement replay passed with candidate sha256:979e601ca26b431daf855a570d4126d1e26d335e9780f7cc522bec9aac439bdc over the same PostgreSQL container, public URL and SDK DSN. The full suite also checked the used-link response through the browser form.
