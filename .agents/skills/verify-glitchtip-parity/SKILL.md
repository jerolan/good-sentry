---
name: verify-glitchtip-parity
description: Verify a bounded GoodSentry flow against the pinned GlitchTip reference and record documented behavior, reference observations, and candidate verification separately. Use for synthetic local checks, including the DSN-only server-error flow.
---

# Verify a GlitchTip flow

1. Identify the flow, expected operator-visible result, and public docs. Use the pinned release documentation and public source to inventory behaviors and determine the shared database contract. Establish observed results through public interfaces. Build GoodSentry independently of GlitchTip implementation and visual assets. Never generate synthetic traffic in production.
2. For the server-error flow, run [the reference recipe](../../../verify/reference/README.md) on a fresh local Compose project. Record its exact image/version and digest, migrations/startup, PostgreSQL image, Sentry SDK version and the revision of the fixture backend (use `git rev-parse HEAD:verify/reference/fixture` on a clean checkout).
3. Send the synthetic exception to the intended project's DSN. Verify its exact event ID in the authenticated project context and capture the observed exception message and stack frame. An SDK ID or successful HTTP ingest response alone does not establish receipt. Record the date, command or public UI/API path, project, event ID and sanitized result. References to earlier runs are historical, not a fresh pass.
4. If a GoodSentry candidate is available, record its immutable image identity and revision. Run the same already-built fixture in the same environment, changing only `SENTRY_DSN` to the local candidate project's DSN. Inspect the candidate's authenticated interface for its separately returned event ID, message and stack under that project. The verifier for GlitchTip's public API does not impose that API as a GoodSentry requirement. If no candidate exists, record **pending**; if a run could not be completed, record the precise blocker instead of claiming parity.
5. Stop only disposable services created for this run, and omit credentials from any stored evidence.

Record three distinct lines per flow:

- **Documented:** source and expectation.
- **Reference observed:** build/digest, SDK, fixture revision, date, result, evidence or blocker.
- **Candidate verified:** image/revision or pending, date, result and independent evidence or blocker.
