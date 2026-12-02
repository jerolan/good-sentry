# Leave a team from the Members roster

Pinned GlitchTip v7.0.0 Chromium canceled the Owner's own Leave action without changing the roster, then confirmed and stayed on the Members view. The Owner retained primary organization ownership. A regular Member could read the roster without a self Leave control. [Pinned roster self-confirmation](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-members/team-members.component.ts#L134)

The previous GoodSentry roster offered delegated Remove and kept self-leave in the Teams directory. The new own-row action uses the same read-only confirmation and scoped self-removal. It requires a managing team role when submitted and returns to the current roster query.

Focused candidate sha256:5668f92212fa89f0d8b087a30463fe7d5256ab4b7a41997d7b729e80524b8bea verified keyboard cancel and confirm, retained pagination, regular and stale Admin denial, a retry, organization isolation and unchanged primary ownership, project key and DSN. Returning GlitchTip read the same team membership absence and original organization ownership on the unchanged PostgreSQL container and public URL.

Focused directory leave and delegated roster removal regressions passed with images sha256:562e8cc52b89bb3406a1ee735849b3eb168c06c712992af754923c8bc8380d81 and sha256:79f04817d333eb5f38c85e2725dec5a7a7fdce6e53f7ab97e2642c4ff2b430ea. Go tests, Go vet and independent scope review passed. Full CI exercises the separate roster and directory confirmation paths and reads the preserved relations with the same PostgreSQL container, public URL and SDK DSN.
