# Confirm organization team deletion in Settings

Pinned GlitchTip v7.0.0 Chromium hid Delete team for a regular Member. The Owner canceled the confirmation and still found the team, then confirmed with HTTP 204 and returned to Teams. The linked organization member and project key and DSN survived. [Pinned team Settings confirmation](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-settings/team-settings.component.ts#L85)

GoodSentry baseline `e956f8de` opened Settings for the authorized Owner and had no browser entry point for its existing team DELETE. The new Settings link opens a read-only confirmation page. Submission uses the existing scoped transaction, checks the current role and requires the team ID displayed before submission. The immutable ID protects a later team that reuses the slug.

Focused candidate sha256:6f2ebf4e8fa2e06bf7934be62edc5d2647266d1bf352f2079888f67f8682a8fc exercised keyboard cancel and confirmation, HEAD without mutation, an invalid submission, cross-origin rejection, a regular Member and an Admin demoted after opening the form, and actual slug reuse. Returning GlitchTip read the absent team and the preserved members, original project keys and DSNs, and unassigned issue. The replacement used one unchanged PostgreSQL container and public URL. The focused REST regression with sha256:810ad45a405bb53d2b418d8739ae40adfc3209fce52c2a0ae0a772ad23a9025e verified that a regular authorized REST DELETE still works without a confirmation ID.

The exact main replacement workflow covers browser cancel and confirm, checks a mismatched ID before deletion, and verifies the surviving project, DSN and issue on return. All writes used disposable local fixtures.
