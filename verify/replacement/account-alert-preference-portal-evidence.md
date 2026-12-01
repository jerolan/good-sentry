# Choose alert preferences for individual projects in the profile

Pinned GlitchTip v7.0.0 grouped accessible projects by organization under Notifications. Chromium selected Default, On and Off by keyboard and reloaded the explicit choice. Changing the account default refreshed the label on inherited rows. Explicit choices on other projects and an independent account retained their values. [Pinned Notifications page](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/profile/notifications/notifications.html) · [Pinned Notifications state](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/profile/notifications/notifications-state.ts)

GoodSentry lists live accessible projects, links them to their project pages and labels each set of three choices with its project name. The page reads the account default and any explicit row. Its origin-protected form applies the same [account and project write scope](account-alert-preference-write-evidence.md) as REST. Selecting Default removes the override and displays the account's effective setting. An empty account shows No projects.

Revision `eca617fc` read the stored overrides by REST while its Notifications page displayed only the account default. The public-route replay checks changed and inherited states, project scope, bearer-only and anonymous form access, origin protection, validation and persisted selection. The browser replay uses a single PostgreSQL, public URL and SDK DSN with two organization groups, real keyboard input, reload and the independent account.

Chromium verified GoodSentry without JavaScript at 320, 768, 1024 and 1440 pixels. Its candidate digest was `sha256:b34fe32c810ece6fc31e434c0743c1a23099f6f5f20c996d22d93f859c011144`. The focused REST regression, including concurrent identical writes, used `sha256:cb83626586ed3971e19822c9500e5895176832d12967a483328d01fdf438b853`.

Go tests, Go vet, native smoke and the full replacement passed. The full replay used candidate digest `sha256:aeeeda9fe44144b0a007ad7a54a5bf98a15dc3cadf655928993c5155ded296a4`.
