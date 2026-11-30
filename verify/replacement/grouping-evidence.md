# Keep a recurring SDK error in the same issue

GlitchTip v7.0.0 uses the error title, crash location and event type for the default grouping key. A fixture with the explicit default fingerprint follows the same grouping. [Pinned identity contract](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/utils.py)

On 2026-11-30 UTC, the [replacement runner](replacement.sh) used two projects and the same Sentry Go fixture in each product. GlitchTip grouped two repetitions and separated a different exception. The previous GoodSentry build added a second issue when it received the next occurrence of the reference error.

GoodSentry image `sha256:d8a5f3244c1bf13784b1d2a48b4dc3d6d230d09ad8086014de65fb483e339894` preserved the issue ID and event count in both directions. Each project retained its DSN and the same PostgreSQL database, with a single service writing at a time. A different exception stayed in a separate issue with one event in each project. A retry of an existing occurrence ID in GoodSentry left the count unchanged.

| First writer | Shared issue ID | Final count | Final Sentry Go occurrence |
| --- | ---: | ---: | --- |
| GlitchTip | 3 | 4 | `4c80ccc0c1b74d6fb0ad74c33479ba1b` |
| GoodSentry | 9 | 3 | `05d0e279378b4cb5a5e6702f4e160691` |

The proof covers ordinary Go exceptions with default grouping. It exercises the GoodSentry issue links and event IDs, and the GlitchTip authenticated event and issue APIs. The native functional smoke also passed. Existing issue records from earlier GoodSentry builds remain available. Previously split issues are not merged automatically.
