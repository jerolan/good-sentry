# Choose the default project alerts from the profile

Pinned GlitchTip v7.0.0 exposed Notifications in the Profile menu. Chromium opened it by keyboard, selected On and Off in Project alerts, observed the successful PUT and reloaded the saved choice. REST read the change and the second account retained its own default. [Pinned profile routes](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/profile/routes.ts) · [Pinned alert controls](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/profile/notifications/notifications.html)

GoodSentry adds Notifications navigation and On and Off choices using the same [account preference operation](account-notification-default-evidence.md). Its form works without JavaScript, displays the selected option read from PostgreSQL and reports on saving. The write requires an account browser session and origin protection. Invalid input leaves the selected value intact.

The previous revision `c4d4a934` read the reference preference over REST but did not link to the profile page. Chromium then changed the default in both applications and verified keyboard navigation, reload, selected state and account isolation with an unchanged PostgreSQL database, public URL and SDK DSN. GoodSentry fit widths of 320, 768, 1024 and 1440 pixels with JavaScript disabled. The public-route replay also checks invalid and repeated choices and the account-only route.

The Chromium replacement used candidate digest `sha256:efb9705f3489326c9eadc6bb9dbbc1554de92d67e9cff9eed483c140d031c9a6`. The focused REST regression used `sha256:31ec4ec6e496fb3f656e3d207a2cc4895833f1da16924354f1713fae44ab8da8`.

Go tests, Go vet, native smoke and the full replacement passed. The full replay used candidate digest `sha256:0936541ee29d9f999b5417ffd9a7f5c15f921010a45457fbe574fba14885bd08`.
