# Change explicit project alert preferences through REST

Pinned GlitchTip v7.0.0 returned 204 when changing an accessible project's preference. On stored 1, Off stored 0, and Default cleared the row. Repeating Default succeeded with the project still inheriting the account preference. The reference accepted boolean and integer representations and enforced the numeric account selector. [Pinned project preference routes](https://gitlab.com/glitchtip/glitchtip/-/blob/v7.0.0/apps/projects/api.py) · [Pinned preference model](https://gitlab.com/glitchtip/glitchtip/-/blob/v7.0.0/apps/projects/models.py)

GoodSentry checks the account selector and live project visibility in the same PostgreSQL statement that saves or clears the override. Valid choices apply only to projects in a live organization accessible to the acting account. Input validation and origin protection precede any mutation. The map continues to show only explicit choices. [Explicit preferences API evidence](account-alert-preferences-evidence.md)

The baseline `b786fac5` read the stored reference override but returned 401 at the missing PUT route. The public replay exercised allowed project transitions, account isolation, origin protection, malformed input and repeats. GlitchTip wrote Off and read the GoodSentry-written On state after return. A separate focused replay returned to the reference after GoodSentry cleared the override, with one PostgreSQL, public URL and SDK DSN throughout.

The focused replacement used candidate digest `sha256:f8e149d289074124dd9d7e8bc6ee452f772873d00724e8a5503e11c8aa684b6e`.

Two concurrent identical writes returned 204 and produced a single explicit override. A subsequent Default removed it, and GlitchTip read the inherited state after return. The concurrent replacement used candidate digest `sha256:6fe782ee3f90c6ed9544c74d499e0ca74593e6fcb5a8e1f2ff255c6f05fac331`.

Go tests, Go vet, native smoke and the full replacement passed. The full replay used candidate digest `sha256:3a5356fb1fdfc39b3d703d0daf3c9e3ccf47a0a5a3350667b4e3d74ee4e345b4`.
