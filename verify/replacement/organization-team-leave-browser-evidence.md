# Leave a team from the browser

Pinned GlitchTip v7.0.0 Chromium opened the Leave confirmation by keyboard and canceled without changing membership. Confirming returned 200 and showed success. The directory kept its original Your teams row and count until reload, then showed Other teams and one member. A regular Member had no Leave control for a joined team in a closed organization. [Pinned directory confirmation](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/teams.component.ts#L139)

The previous GoodSentry Teams view offered self-join and lacked browser leave. The native confirmation page keeps Cancel as a read, sends a protected POST on Leave, and uses the [same scoped removal transaction](organization-team-leave-evidence.md). GoodSentry returns to a fresh Teams view and retains its pagination query.

Focused candidate sha256:65d79977e5b22193cfaa97143cf2bc6382c51ecae00d4fa8614426cf6d6df12f exercised cancel, confirm, closed membership, stale Admin authorization, cross-origin and outsider denial, updated group and count, and retry. Returning pinned GlitchTip read the absence of the team membership and the original organization membership, project key and DSN on the unchanged PostgreSQL container and public URL.

Focused REST removal and browser join regressions passed with images sha256:63dc4fee32db1957a09acb460b5f31702e39aec6aea0166570c0ca640abd1308 and sha256:59e831836a7d8354d1e0df7bc4dcd8d4f9b3a4029b115d3cb85925ee9eeea126. Go tests, Go vet and independent scope review passed. Full CI exercises the native browser form and reads both the joined and left teams on the same PostgreSQL container, public URL and SDK DSN.
