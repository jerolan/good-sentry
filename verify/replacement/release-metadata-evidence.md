# Edit existing release metadata

GlitchTip v7.0.0 exposes source reference and release date updates on both its organization and project release routes. A release attached to multiple projects stores one version and one set of metadata. [Pinned release API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/api.py) · [Pinned release schema](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/schema.py)

A disposable reference fixture attached `edit@2.0` to two projects and recorded an SDK event, commit, and deployment. Both GlitchTip update routes edited the source reference and date on the same release. The prior GoodSentry portal had no metadata editor.

The native smoke rejected a malformed update, accepted explicitly clearing both fields, and accepted a timestamp with an offset. The portal showed that instant in UTC with its milliseconds after restart. The existing event link, repository, commit, and deployment remained available.

On 2026-11-30 UTC, the [replacement runner](replacement.sh) read the reference metadata in GoodSentry image `sha256:7c7efe8c4199ebeda0e5b449d9457a958438f6791b95c018c72d341b1a7c28b4`. GoodSentry updated the source reference and release date through one project's release page. Both project views showed the change with the same version, event link, commit ID, and deployment ID. The scoped read account could not submit edits.

After the switch back, GlitchTip returned the edited values through both release routes and retained both project links and the original event, commit, and deployment. Both services used one PostgreSQL container, the same public URL and SDK DSN, and one active writer at a time.
