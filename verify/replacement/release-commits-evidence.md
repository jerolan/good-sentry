# Associate an ordered commit list with a release

GlitchTip v7.0.0 replaces a release's commit list with the submitted order. It counts the full list and retains the first 1,000 entries. The commit API exposes the ID, message and optional author fields. [Pinned release commit API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/api.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) associated two synthetic commits with `ship@2.0.0` through the reference API. The released version retained its source metadata and its first deployment. The previous GoodSentry portal had no commit association form.

GoodSentry image `sha256:627c62d5a81dbabd3eb3bed3d00e36535e7c27f07e23520532b08c265c3699c7` showed both commits, in order, with their original messages and author fields. The operator replaced the list with three ordered commits. GoodSentry retained both deployment records and the release's existing source reference. The scoped read account could not replace commits, and the control project could not open the release.

After switching back over the same PostgreSQL database, GlitchTip returned the three replacement commits in the submitted order, with their original IDs, messages and author fields. The release API reported three commits and two deployments and retained the source reference and release date. Both services used the same public URL with one writer active at a time.

The native smoke replaced a fixture commit list and read it with the existing deployment before and after restart. A native upgrade from `437f714` preserved the original error data, DSN, release and deployment, and accepted the release's first commit.
