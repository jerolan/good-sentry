# Open an issue list filtered by a tag value

GlitchTip v7.0.0 links issue tag values to its issue list and supports exact tag key and value searches. Status, environment and text criteria can apply to the same results. The reported occurrence count covers the whole issue. [Pinned tag links](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/issues/issue-detail/issue-detail-tags/issue-detail-tags.component.ts) · [Pinned issue filters](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/services.py)

GoodSentry links a tag value to the current project's issue list. The tag stays active during changes to status, environment, text and sort. **Clear tag** keeps those criteria. Shared mode filters values from the existing GlitchTip tag aggregates. Native mode filters environment and release values on its own occurrence records. Structured query tokens and ingestion of additional tag fields are tracked in [issue triage](https://github.com/jerolan/good-sentry/issues/15).

The local fixture sends a distinct release and a custom tag whose value contains spaces and an ampersand. The authenticated flow checks the URL encoding, exact tag match, project boundary, empty results, and clearing the tag. The replacement also checks the total occurrence count through release and environment filters after another SDK occurrence.

On November 30, 2026, both services found the same custom-tagged and release-tagged issues through their public interfaces. Following the tag link kept the issue list scoped to its project. The SDK recurrence kept the original issue ID and produced a total of three under the combined release and environment filter after switching back. The replay used one PostgreSQL 18.7 container, public URL, and SDK DSN. The native smoke confirmed the release-tag link before and after restart. No migration was required.

Candidate image digest from the replacement run: `sha256:5e34c98112fb46681b7e901f231290d29c9575b7608c9f47d228eafe300b15da`.
