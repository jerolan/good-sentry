# #9 · Consultar los reportes de usuarios de un issue

**Referencia observada.** El 4 de diciembre de 2026, GlitchTip v7.0.0 (digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) mostró la pestaña **User Reports** en el issue `1`. Chromium abrió `/recheck-sdk/issues/1/user-reports` desde el detalle y mostró los dos reportes, primero el más reciente. Las [rutas REST fijadas](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/user_reports.py) devolvieron los mismos documentos por ID del issue y con el slug de la organización. Con `limit=1`, la ruta por issue devolvió el total y un enlace para continuar al segundo reporte.

**Candidato verificado.** GoodSentry (imagen local `sha256:d27be46a1bf8fb1b7f82987907d539bd1b1fc6a7c5fdcbdea8cbbc9dac7b7874`) devolvió los mismos documentos y continuó el cursor inicial de GlitchTip. Aceptó un reporte asociado a una nueva ocurrencia del SDK Go 0.50.0 en el mismo issue. Playwright 1.58.2 abrió **Projects → proyecto → Issues → issue → User reports** y comprobó el orden y el correo sintético. Con `limit=1`, pulsó **Next page**, **Previous page** y **View reported event**, y abrió la ocurrencia exacta. Se conserva el enlace de GoodSentry a la ocurrencia en la vista nueva. Pasaron las pruebas Go de `./internal/portal` y `./cmd/goodsentry`.

**Reversión.** GlitchTip volvió a mostrar los tres reportes en Chromium y por ambas rutas REST, y leyó la nueva ocurrencia en el mismo issue. Se conservó el contenedor PostgreSQL 18.7 `c71b57ca5ef597fe313663c3e6bffd07ff0617f6db6446c4f9b98154f2795352`, el origen local `http://127.0.0.1:57001` y la DSN original de la [fixture Go](../reference/fixture/) (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`). Se detuvo cada aplicación antes de arrancar la otra y se retiró la fixture al terminar.

| Reporte | Ocurrencia SDK | Escritor |
| --- | --- | --- |
| 1 | `d95c58d67bfa41dab2a506497e55a53f` | GlitchTip |
| 2 | `b0cd6b2d299e4a5d8a45381ec534ec85` | GlitchTip |
| 3 | `3cd288b03a2d47ddad0393be1e2682c5` | GoodSentry, leído por GlitchTip |

## Repetir

Use una fixture aislada con el proyecto `synthetic-backend` y compile la fixture Go como `TRABAJO/sdk`. Con el mismo DSN, emita dos ocurrencias del SDK y use `verify/fixtures/feedback_submit.py legacy ID MARCADOR` con los marcadores `referencefirst` y `referencesecond`. Guarde en `TRABAJO/sdk.json` el slug `org`, `dsn`, `token` local con `event:read` y `login` de la cuenta de fixture (campos `email` y `password`). Guarde en `TRABAJO/reports-proof.json` el ID del issue como texto en `issue` y la lista devuelta por GlitchTip en `reference_rows`. Mantenga estos archivos privados.

Ejecute [la comparación REST](issue-user-reports.py) y [las aserciones Playwright](issue-user-reports-browser.mjs) con los argumentos `FASE ORIGEN_LOCAL TRABAJO`, en las fases `reference`, `candidate` y `return`. El script REST de la fase `candidate` crea el tercer reporte sintético. Para Playwright, el script acepta `PLAYWRIGHT_CORE_PATH` y `GOODSENTRY_TEST_CHROMIUM` cuando se reutilizan instalaciones existentes.
