# Create an organization team from the browser

Pinned GlitchTip v7.0.0 Chromium opened New team from the Teams directory. It canceled one draft and saved a team by keyboard. Reload showed one creator and zero projects. A regular Member could read the team. Typing a space produced a hyphen and kept the input's casing. [Pinned New team form](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/new-team/new-team.html)

GoodSentry previously showed the directory without a creation action. It opens a native form for eligible accounts and uses the existing atomic team and creator membership statement. The form converts spaces to hyphens before shared validation, keeps slug casing and returns to Teams after saving.

Focused candidate image sha256:fe11acd0f4d2b6244e4209136c051723374b5413f5baf081f4413347190694c6 canceled a draft without a write, created one team by keyboard and reloaded the same slug and creator. It rejected duplicate, invalid, cross-origin and outside-organization requests. The form became available to an Admin and refused a stale submission after that account became a Member. Returning GlitchTip read the new team and creator next to the original teams on the same PostgreSQL container and public URL.

Focused REST creation and browser directory regressions passed with images sha256:2ed4b46fb7aa18cd98229c7fb4549fc3f67a95705a96a3e7254caa9babb2bf58 and sha256:74839280125e851fb31c50cd437f27199987f521e24533bbf72c7907ba5b0c26. Go tests, Go vet and independent scope review passed. Full replacement in CI checks both REST and browser creations with the same PostgreSQL container, public URL and SDK DSN.
