# Sort project issues by time, frequency, and priority

GlitchTip v7.0.0 offers Last seen, First seen, Most frequent, Least frequent, Highest priority, and Lowest priority. Priority combines the logarithm of the total occurrences with the last-seen time. The equivalent API ordering is exercised through the organization issues endpoint with its project and environment filters. [Pinned UI](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/issues/issues-page/issues-page.ts) · [Pinned ordering](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/services.py)

GoodSentry shows these six choices on the project issue list. Last seen is the default. Each ordering uses the issue ID as a final tie-breaker. Status and environment narrow the issue list while sorting still uses each issue's entire history.

The replacement fixture sends two occurrences of an older issue and one of a newer issue through the fixture SDK. Before any recurrence, Last seen places the newer issue first while First seen and Most frequent place the older issue first. The replacement sends another occurrence of the older issue, so it moves to the front of Last seen and keeps its issue ID and First seen position. A retry of that occurrence leaves its count at three.

The November 30, 2026 run verified all six orders on both sides of the recurrence in GlitchTip and GoodSentry. Each switch kept one PostgreSQL 18.7 container, the original public URL, and the original SDK DSN. The native smoke separately verified all six options, status and environment together, invalid order handling, and the same list after a process restart. The release uses the existing history in both storage modes and adds no migration.

Candidate image digest from the replacement run: `sha256:f887208df25981773ea0c2334dab65caf063cff02e6b65e60724ac3bfc9a3588`.
