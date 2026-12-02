# Change an organization member role from the browser

Pinned GlitchTip v7.0.0 Chromium opened the member detail from the roster. It selected Admin, saved with the keyboard, and reloaded the same member with the selected role and team. The public request returned HTTP 200. [Pinned member role form](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/members/member-detail/member-detail.component.html)

GoodSentry previously supported the role change by REST. The browser detail now exposes the permitted choices and uses the same transaction and live scoped authorization. After a successful form POST it redirects to the same detail page. A rejection of the last active Owner change displays the current saved role and the error.

Focused candidate image sha256:c173515241610b2d453cde0f2ce841302033e9512169d7003c3198437dd1bf1c changed Member to Admin with the keyboard, reloaded the selected role and verified the team. The member with the Admin role could read the detail and received HTTP 403 on the form write. A cross-origin form attempt received HTTP 403. A sole Owner received HTTP 422 on a demotion attempt. Returning GlitchTip read the same member and team with the saved role on the unchanged PostgreSQL container and public URL.

Existing Chromium member detail and invitation regressions passed with images sha256:29833a5836c942e0c38686ab8581dcfaa2442238199ef99bfb0d6d777b2938a4 and sha256:003c0baff5b9c5aca0ca0aaa49cb150ff1daf4564c49ad518e73279e1f95e589. Go tests, Go vet and independent review passed. Exact full CI checks the browser guard and the REST role write and switches back using the same PostgreSQL container, public URL and SDK DSN.
