# Open a project issue by its short ID from the issue list

Pinned GlitchTip v7.0.0 trimmed and matched an opted-in short ID case-insensitively. A found project issue returned the complete list summary, normal hits metadata and `X-Sentry-Direct-Hit: 1`. The direct match ignored a conflicting numeric selection and environment. The reference still applied ordinary filters on a miss or with the option disabled, and kept event UUID lookup and access scope. [Pinned project route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L692)

GoodSentry baseline 0fc23ae41961c9e47d18fad7571c4e8e764d623b returned HTTP 422 for the option. Focused candidate sha256:a4229844b84068107bd735cbc558eb60b91d092c31204d0038605aa1ebf9f1a7 reproduced the reference's short-ID results and captured a new SDK event. Both services found the old and new issue summaries by short ID on the unchanged database, URL and DSN. The tracked replacement suite tests the old and new summaries, headers, filter override and disabling, and project scope.

The organization-level short-ID endpoint and other list query features have separate acceptance criteria.
