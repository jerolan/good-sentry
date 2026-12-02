# Create the first organization in the browser

Chromium observed the pinned GlitchTip v7.0.0 sign-in guard, return to the requested creation page, focus in the name field, keyboard submission and successful navigation. The home page showed the newly created organization's name and empty project guidance. A second ordinary account without memberships reached the same form. Its request returned HTTP 403 and stayed on the form after the first organization existed. [Pinned browser flow](https://gitlab.com/glitchtip/glitchtip-frontend/-/tree/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/new-organization)

Baseline GoodSentry 239f1a31 returned HTTP 401 for the direct browser route. The candidate resumes the form through sign-in and uses the same creation transaction as its REST endpoint. The dashboard offers links to the account's organizations and scopes the selected workspace to that membership.

Chromium submitted the first organization by pressing Enter after sign-in. The resulting dashboard displayed its name and empty state, and the selection survived a reload. A second account kept its draft after the server refused creation and saw the refusal as text. It could neither select the first account's organization nor see it in its catalog. Returning to GlitchTip on the same PostgreSQL and URL, Chromium displayed the organization created by GoodSentry. The public membership API returned the original sole owner.

Focused Chromium replacement passed with candidate sha256:0239dc27dbd7b9dc5a391f571b32c6f13e9580b8e496509fc13631e184768a01. Go tests, Go vet and independent source review passed.

The REST creation regressions passed on candidate sha256:b07772c3e19054bad20763a8a6beeb5cdfa0ec40d56d70ff627d9203397e061e in closed mode, including the simultaneous bootstrap, and candidate sha256:dfd674be56223d69fdc8da999bf271a41955b08934c1f016036f22fcd9d2e48f with additional creation enabled. Native public functional smoke passed. The full replay passed with candidate sha256:4d81854922aa7a41381aeef367c3f2c5c22629c849ef0e2973967ff26bb86745 over the same PostgreSQL container, public URL and SDK DSN.
