# Join a team from the browser

Pinned GlitchTip v7.0.0 Chromium activated Join team by keyboard and displayed its success confirmation. The directory still showed the row under Other teams with one member. Reload showed the row under Your teams with two members. A regular Member saw the row without Join in a closed organization. [Pinned Teams directory](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/teams.component.html)

The previous GoodSentry release offered the REST join and a browser directory without the Join action. The new form uses the [same scoped membership transaction](organization-team-join-evidence.md), checks current eligibility when submitted, and returns to the refreshed directory with its pagination query. The updated group and count appear as soon as the form returns.

Focused candidate sha256:5271615145b71f714b47a06ff9faae4a91dd961651497f0a2a264dac47a9ba08 exercised keyboard join, open and closed controls, stale Manager permission, cross-origin and outside-organization denial, preserved pagination, a retry, and navigation to the resulting team roster. Returning GlitchTip read one new membership alongside the original memberships and linked project key and DSN on the unchanged PostgreSQL container and public URL.

Focused REST membership and browser Teams directory regressions passed with images sha256:90bc3269f33aa1b6cd8a83ec861b6e121b26dc66c7174dda05304446ca589ec5 and sha256:a66b2a1194d41bc61d817cba3d2c613dfa5bf7350bcc2aa9f90d6314ed35bfbb. Go tests, Go vet and independent scope review passed. Full CI joins through the browser form, leaves through the REST path, and verifies returning GlitchTip using the same PostgreSQL container, public URL and SDK DSN.
