# Filter project issues by status and environment

GlitchTip v7.0.0 recognizes `is:unresolved`, `is:resolved`, and `is:ignored` in issue search. The environment criterion restricts which issues appear. Each returned issue still reports its full occurrence count. [Pinned issue filter](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/services.py)

GoodSentry exposes Status and Environment on the project issue list. Applying them together returns their intersection and keeps both selected values. When the criteria have no matching issue, the portal shows that result explicitly. The stored status controls the filter, so a recurrence that reopens an issue moves the existing issue between the results.

The native smoke changed an issue's status, verified the filter and the total before and after the change, and reread the same selection after restart. This increment does not migrate data.

The replacement ran GlitchTip → GoodSentry → GlitchTip over the same PostgreSQL container, public URL, and SDK DSN. Before the first switch GlitchTip created the two issues in overlapping environments and set their statuses. GoodSentry returned the same matching issue IDs and totals, including with an empty intersection. An SDK occurrence then moved the resolved issue to Unresolved, with the same issue ID and all three occurrences. GlitchTip confirmed the resulting match and count after returning.

Candidate image digest from the replacement run: `sha256:3c2d35c687ad7ab6df44bd9df9c23e6818cb434cdc8532a9f4ed566362dfc10a`.
