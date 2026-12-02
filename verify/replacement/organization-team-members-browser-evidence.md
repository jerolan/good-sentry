# Read a team's member roster in the browser

Pinned GlitchTip v7.0.0 opened the selected team from Teams. Chromium verified the joined and other team rosters, a pending member, the empty roster, keyboard navigation back to Teams and the link to an organization member's detail. [Pinned Members page](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-members/team-members.component.html)

The previous GoodSentry directory rendered team slugs as text. Team links now open a distinct roster route. The view reads the existing scoped REST catalog and creation date from the same query. It distinguishes a team with no members from a missing team or an empty cursor page.

Candidate image sha256:015e32875e57cb0cc086c117853a92f2b392daf5535fc6c377f058ea8b8325b8 exercised the route in Chromium. It checked date, linked and pending membership, member detail, other team isolation, the empty team, previous and next cursors, missing team, and an outside account. Its REST member documents matched the pin. Returning GlitchTip read the same team rosters on one PostgreSQL container and public URL. The fixture read the signed-in member's login timestamp through its account profile and used a scoped token on return to avoid a second owner's login changing a nested timestamp.

The scoped REST team member catalog and browser directory regressions passed with images sha256:ef6f850304977e88d1b6594103039c2eb7c10bf78f77c84e6bbccc1a6dfd4565 and sha256:79566eabca7d0184141948b407b626d1e03abb82fb825e4a179a8d3fe5d8e863. Go tests, Go vet and independent scope review passed. Full CI includes a visit from the directory to the member roster and runs replacement using the original PostgreSQL container, public URL and SDK DSN.
