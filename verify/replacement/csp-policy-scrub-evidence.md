# Apply the effective policy to CSP report text

GlitchTip v7.0.0 uses the effective project or instance policy on a CSP submission before it generates an issue title. That title uses the stored directive and the origin of the stored blocked URI. [Pinned CSP endpoint](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/api.py) · [Pinned title generation](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/process_event.py)

GoodSentry applies the policy to the URLs, directive, policy text and script sample before generating the title and storing the report. The disposition and numeric fields keep their schema types. When a stored project policy cannot be parsed, GoodSentry filters the report text and preserves the structural fields that GlitchTip needs to read the occurrence.

The fixture sends a loopback CSP report with synthetic text in both URLs and the sample, then reads the resulting issue and event through an authenticated interface. It covers the global policy, a project opt-out and a project that explicitly selects the blocked URI and script sample. A separate fixture checks that GlitchTip can read a report GoodSentry wrote using its malformed-policy fallback.

On November 30, 2026, the unmodified candidate kept the original email text in a newly submitted CSP URL. The verified candidate returned the same report fields and title rules as GlitchTip in all three policy cases. GlitchTip read both generations after returning to the same PostgreSQL 18.7 container, public URL and reporting DSN. It also read the fallback report with its original event ID and valid disposition. The native smoke reread the redacted occurrence after restart. The storage layout is unchanged.

The shared replacement candidate image digest was `sha256:f4156f43bb86cad9be69a6dfea8fea8624a8557918e905018a65c2e34b9f8c09`.
