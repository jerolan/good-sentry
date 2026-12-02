# Confirm removal of a pending invitation from Members

Pinned GlitchTip v7.0.0 let a Manager choose Remove in a pending member's action menu. An Admin saw no action. A pending Owner was beyond the Manager's role ceiling. Cancel made no DELETE and the invite was still valid. Confirm sent one 204 and stayed on Members. The selected invitation disappeared and the independent link remained valid. [Pinned Members action menu](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/members/members.component.html#L37)

GoodSentry baseline da941829a41514d2d8a08d42b130a021aa7d06a4 displayed the pending invitation and lacked the browser action and confirmation. Focused candidate sha256:f1df545a091322f3c0f0fa1661aac93aa992dc0f3eb816efc975dbe636f28c1b exposed Remove invite for the scoped row, opened a read-only keyboard-accessible confirmation, kept the roster page on Cancel, and denied mismatched or unauthorized submissions. A separate control invitation was accepted while its former removal form was open. The stale form returned 404 and the linked membership remained. A valid confirmation returned 303 to the same Members page and the retired link returned 404 for preview and acceptance.

Returning GlitchTip verified both revocations on one unchanged PostgreSQL container, public URL and SDK DSNs. The account, its other organization and the accepted control membership remained. GlitchTip read the independent invitation and old and new captures and accepted GoodSentry's replacement invitation. The browser route selects only a pending member under the shared transaction. Existing REST still uses current state and its applicable permissions.

Full CI includes the read-only form regression and the original REST revocation.
