# Add another organization member to a team from the browser

Pinned GlitchTip v7.0.0 Chromium offered a chooser on the Members view for an eligible actor, excluded already assigned members and added a pending organization member. Reload showed the pending member in the roster. A regular Member could read the roster without the Add action. [Pinned team member form](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-members/team-members.component.html)

The previous GoodSentry release had a read-only roster and a scoped REST assignment. The browser now offers unassigned linked or pending organization memberships to a team Admin, Manager or Owner and uses the same scoped assignment command. The refreshed roster retains its page query.

Focused candidate sha256:75d618dad6938d0ade660588773b4f23d386efa6c730a9026a47cb6a961f56ea exercised eligible options, linked and pending targets, stale roles, unrelated membership IDs, blank input, cross-origin rejection, a retry and the same team project and key. Returning GlitchTip read both assignments and the original project DSN on the unchanged PostgreSQL container and public URL.

Focused REST membership and browser roster regressions passed with images sha256:0ece795687fd766f10090344f04566b2d5c419e4bab65ab283b35ba5527a03bc and sha256:ef08defe2519179e060715ad3e5342e9117b11bb367b00727ea6b811900857bc. Go tests, Go vet and independent scope review passed. Full CI also assigns a pending invitation from the browser and verifies its existing team associations when GlitchTip accepts it on the same PostgreSQL container, public URL and SDK DSN.
