# Inspect issue tags and navigate by environment

GlitchTip v7.0.0 shows tag values and their shares in the issue detail. An environment value links to an environment-filtered list. Its REST tag summary supplies the counts used in that view. [Pinned tag panel](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/issues/issue-detail/issue-detail-tags/issue-detail-tags.component.html) · [Tag summary evidence](issue-tags-api-evidence.md)

GoodSentry displays the ten leading values per key with occurrence counts and whole-percent shares. Additional values contribute to an Other values row. The environment links scope the list to the current project. Native mode derives environment and release tags from its stored occurrences. Shared mode reads the same aggregate rows as the organization REST summary. Navigation by other tag keys is tracked in [issue triage](https://github.com/jerolan/good-sentry/issues/15).

On November 30, 2026, the replacement compared the authenticated GoodSentry detail with GlitchTip's public REST results. It confirmed the displayed values, counts and rounding for the original tags and again after an SDK recurrence and retry. Following each tested environment link kept the original project, showed the intended issue, and excluded the other issue. GlitchTip agreed on the updated aggregate when it resumed on the same PostgreSQL 18.7 container, public URL, and SDK DSN. The native smoke also verified the environment and release counts and links before and after a restart. This increment adds no migration.

Candidate image digest from the replacement run: `sha256:a0455499a73bd61d54134af9c3a30d5ef1e348d2b47b393abcf592839f7e1aad`.
