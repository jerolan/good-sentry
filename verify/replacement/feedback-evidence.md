# Feedback linked to an existing occurrence

The pinned GlitchTip v7.0.0 reference accepts a legacy `user_report` item, a modern `feedback` item with `contexts.feedback.associated_event_id`, and the DSN-bound embedded script at `/api/embed/error-page/`. The issue report API returns the name, email, comments and linked event ID. [Pinned envelope schema](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/schema.py) · [Embedded route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/embed_api.py) · [Issue reports API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/user_reports.py)

On 2026-11-30 UTC, the [feedback fixture](../fixtures/feedback_submit.py) submitted one report per existing occurrence. Chromium executed and submitted the embedded form in both services. The previous GoodSentry build returned HTTP 204 to the legacy report-only envelope, while the pinned reference returned 200 and exposed the report.

| Report path | Associated event from GlitchTip | Associated event from GoodSentry |
| --- | --- | --- |
| Legacy `user_report` envelope | `3e5bd831e3b54c3e8b6e22f8f769e14a` | `5a97087aa071481eac36f52d97c0b272` |
| Modern `feedback` envelope | `839ea6ecf5af41d09177d06918a4abc2` | `06b2955ce62a44c7ae89498f32937289` |
| Embedded browser form | `dc06b0e2501e4933ae91f202d780b49d` | `25f56e87df484335a8d92e8816ac68f9` |

The [replacement runner](replacement.sh) used GoodSentry image `sha256:bfdd4e6c1432dfde9b8fe791c7b96cc8b9b68e8440abcebf8967bb45b4227eca`. It verified all six reports through authenticated issue views, including the exact associated event and the submitted values. After switching back, the pinned GlitchTip API returned all six associations. Both services used the same PostgreSQL database, public URL, and SDK DSN, with a single active writer.

The native smoke confirmed all three report paths and retained each association after restart. A separate local migration from `cda91f9` retained the original DSN, Go SDK exception, CSP report and browser context. In that upgraded instance, Chromium submitted an embedded report tied to event `f1d94d2317cc43ffab0432741cbd23c6`. The official Sentry Browser SDK 11.7.0 also submitted feedback tied to `0714f07cd4c34f86b7616c4c06b12a5c`.

This run exercised feedback linked to a recent event. In the pinned reference, a report without a matching recent occurrence remains unlinked and is absent from the issue's report list.
