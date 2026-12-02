# View organization member detail in the browser

Pinned GlitchTip v7.0.0 opened linked and pending membership detail from the roster. Chromium observed the membership date, role, assigned team or empty-team state, pending label, and back link. A regular member could view these details. [Pinned member detail view](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/members/member-detail/member-detail.component.html)

The baseline roster lacked a member detail link. GoodSentry uses the same scoped detail query and member documents as REST. It renders the date as Joined for a linked membership and Invited for a pending invitation, where the database date records when the invitation was created. The browser page shows roster data and team names within the organization scope.

Focused Chromium candidate image sha256:9a4e97b70221f64b4b0353af80749e21129c6d30a52db2ed444225f96b48f3d3 followed the roster links and back link by keyboard, showed the original role and team, pending date and empty-team state, and primary-owner status. An outside account received HTTP 404. Returning GlitchTip read the same linked and pending memberships and team from the unchanged PostgreSQL container and public URL.

Existing REST detail and browser roster regressions passed with images sha256:36cf3ecbbde9baba12fdbe4b0dd968e6e921a0ce010700f2ef90f74cf8236331 and sha256:77b6ac87894b9202698ccafa62df66c1b87e9e7d71080dda47be5ece1c498f3e, respectively. Go tests, Go vet, and independent review passed. Full CI checks that the owner of a newly created organization can open its detail in the portal and uses the same PostgreSQL container, public URL and SDK DSN when switching back.
