# Apply the effective policy to SDK context and breadcrumbs

GlitchTip v7.0.0 applies the effective policy to the SDK event's contexts and breadcrumbs before persistence. It processes structured values and key-value pairs as well as text, while keeping the surrounding event usable. [Pinned event ingest](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/views.py) · [Pinned scrub policy](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/pii_scrubber.py)

GoodSentry applies the same configured policy to these two sections in both storage modes. The browser fixture checks nested dictionaries, a numeric and boolean value, null, a sensitive key in a pair, an allowed key and a Unicode email inside breadcrumb text. A project with an explicit opt-out retains the submitted values. The remaining event sections are tracked in [#34](https://github.com/jerolan/good-sentry/issues/34).

On November 30, 2026, the pinned reference returned the expected context and breadcrumb values for a Chromium exception and message in each policy. GoodSentry displayed the original occurrences and wrote new ones with the same values under both policies. GlitchTip read both generations after being restarted on the same PostgreSQL 18.7 container, public URL and SDK DSN. The native smoke confirmed redacted and allowed values before and after a restart. This increment reuses the existing storage layout.

The shared replacement candidate image digest was `sha256:a2eb38ad301a012905b58fa96d586465f81aed0719538fcfd06fe57715ace47f`.
