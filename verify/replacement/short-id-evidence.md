# Look up an issue by its short ID

GlitchTip v7.0.0 exposes an organization-scoped lookup for a project slug plus base-32 issue number, such as `REFERENCE-FIRST-1`. The public response contains the canonical code, project slug and issue ID. [Pinned lookup API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) resolved the reference issue from a lowercase code. The same code returned 404 in the authorized control organization, and an unknown code returned 404 in the original organization. The prior GoodSentry portal returned 404 for lookup of the known reference issue.

GoodSentry image `sha256:cd26d249931143fbd32a18691ac92f08523dda1a5dbfc09a3a9bb424483aa812` exposed a lookup form with an organization selector. It redirected a lowercase code with surrounding whitespace to the original issue and showed its existing occurrence. The control organization, unknown IDs and malformed codes returned 404. GoodSentry displayed the canonical code for the issue it created, and GlitchTip resolved it after switching back.

| Short ID | Issue ID | Initially created by |
| --- | ---: | --- |
| `REFERENCE-FIRST-1` | 3 | GlitchTip |
| `CANDIDATE-FIRST-1` | 9 | GoodSentry |

The runner retained the same PostgreSQL database, public URL, and DSNs with a single writer. Both codes resolved in the reference again after the return. The native test resolved `VERIFIED-NATIVE-ONBOARDING-3` before and after restart. An upgrade from `ed767b9` also resolved `_PROJECT-1-1` to the existing issue and event on a project created before native project slugs were stored.
