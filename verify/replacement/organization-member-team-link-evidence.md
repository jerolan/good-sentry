# Open an assigned team from member detail

Pinned GlitchTip v7.0.0 linked an assigned team from the Teams panel on organization member detail. In Chromium an ordinary member followed it by keyboard, found the right team and its members, and returned to the same member detail. The disposable fixture had an identically named team in another organization. Its members stayed out of the selected roster. The pending membership without a team showed No teams. [Pinned member team links](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/members/member-detail/member-detail.component.html#L77)

GoodSentry baseline 98171d86812b9a15d91e0d59ed4b3c47df47a842 showed the assigned team as plain text. Candidate sha256:4dc4621314ed8343a920f6a76129e80e31b654585719149743b68e51b40ea4a6 links the existing scoped team roster using the organization and team slugs already read for this member. Chromium exercised the same keyboard round trip, roster isolation and pending empty state. Returning GlitchTip read the same organization members and team assignments on one unchanged disposable PostgreSQL container and public URL.

The full replacement test follows the scoped team link through the public portal and includes the unchanged shared SDK DSN and capture readback.
