# CSP reports through the project reporting URL

GlitchTip v7.0.0 publishes a project security URL at `/api/{project}/security/` with the project key. A page uses that URL in its CSP `report-uri` directive. The browser sends `application/csp-report` with a single `csp-report` object. [GlitchTip setup](https://glitchtip.com/sdkdocs/python-django/) · [Pinned security route](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/api.py) · [CSP report format](https://www.w3.org/TR/CSP3/#reporting)

On 2026-11-30 UTC, the [HTTP fixture](../fixtures/csp_report.py) posted a report-only stylesheet violation and expected HTTP 201. The previous GoodSentry build rejected the route with HTTP 401. The sharing test then passed against the pinned GlitchTip and Linux amd64 GoodSentry image `sha256:579eec14d21de12aa1ff3886fac7284de04fec8dc77891a9bdd33b8cff5e329f`.

| Interface | Observed result |
| --- | --- |
| GlitchTip before switching | The authenticated project issue list included the CSP issue. Its latest event returned ID `2ea855c94c3940ff82bfce28de3f83c4`, directive `style-src-elem`, report disposition, document URI, blocked stylesheet URI and HTTP status 200. |
| GoodSentry | The project displayed the same reporting URL. The occurrence page rendered the original report and the newly posted report `5d46eca90c8f472f8f094a61ec85cd3f` with its own document and stylesheet URIs and effective directive. |
| GlitchTip after switching back | The authenticated API returned the original event and the event written by GoodSentry, with the expected CSP entry fields. The control project's event endpoint returned 404 for each tested cross-project read. |

The [replacement runner](replacement.sh) kept the same PostgreSQL container, connection URL, public origin, SDK DSN and CSP reporting URL. It stopped each service before starting the other. Modern and legacy SDK error regressions passed in the same run.

On the native schema, a separate local upgrade seeded error `f9857349039948c181024373ac5f52ca` using `f5177f2` and upgraded the same database to the new version. The portal retained the exact project DSN and existing occurrence. Chromium 156.0.8078.4 then visited a disposable loopback page with a report-only style policy. GoodSentry stored browser report `928ba900dbb44d82a013d46fcd0218dc`, and the authenticated portal displayed the document, blocked stylesheet and effective directive. The native functional smoke also preserved its HTTP fixture report through a restart.

This evidence covers the pinned release's single-report `report-uri` flow.
