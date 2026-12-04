# #15 · Cambiar el estado de un issue desde el navegador

**Documentado.** La [API de estado fijada](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L246) acepta los tres estados básicos y la resolución hasta la siguiente release del proyecto.

**Referencia observada.** El 4 de diciembre de 2026 UTC, GlitchTip v7.0.0 (digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) mostró **Resolved**, **Unresolved**, **Ignored** y **Resolve in next release** en el menú de `/recheck-sdk/issues/1`. Playwright verificó abierto → resuelto → ignorado → abierto → resuelto hasta la siguiente release. La última operación devolvió `statusDetails.inRelease = goodsentry-reference-fixture@1` y conservó el resultado al recargar.

**Candidato verificado.** GoodSentry (imagen local `sha256:77aa483afdc0eea72ca31a7e8ff465db98539232ac59a7172655fb3f1ff3b497`) mostró la resolución heredada. Playwright 1.58.2 usó **Projects → proyecto → Issues → issue → Status → Change status → Save status** para reabrir, resolver, ignorar, volver a abrir y resolver hasta la siguiente release. La resolución quedó vinculada a la misma versión después de recargar. Una captura nueva del SDK con `@1` conservó el estado resuelto. Pasaron las pruebas Go locales de `./internal/portal` y `./cmd/goodsentry`.

**Reversión.** GlitchTip leyó inicialmente la resolución escrita por GoodSentry. La captura `@2` reabrió el issue `1`, como mostraron el navegador y la API. Se conservaron la PostgreSQL 18.7 del contenedor `7a8b32d10fbc131e5d1ae8e6ab775b655e60b4441bff90424234faeac5d770c6`, el origen `http://127.0.0.1:57423` y la DSN del [SDK Go 0.50.0](../reference/fixture/) (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`). Cada aplicación se detuvo antes de arrancar la otra. Se retiró la fixture al terminar.

| Ocurrencia SDK | Resultado |
| --- | --- |
| `99b4b63b9be14caca4551a7fdbd09bfa` | GlitchTip creó el issue con `@1` |
| `a12abd08a4b94149a061756ad53a59a8` | GoodSentry agrupó la recurrencia `@1` y mantuvo la resolución |
| `fa4ec400decc437e8c36a066aafe62a5` | GlitchTip agrupó la recurrencia `@2` y reabrió el mismo issue |

## Repetir

Use una fixture aislada con una cuenta de su organización, la DSN local y un evento del SDK con la versión predeterminada `goodsentry-reference-fixture@1`. Guarde en `TRABAJO/sdk.json` el slug `org`, `dsn` y un objeto `login` con `email` y `password`. En `TRABAJO/status-proof.json` guarde el ID del issue como texto en `issue`. Mantenga privados ambos archivos.

Ejecute [las aserciones Playwright](issue-status-browser.mjs) con argumentos `FASE ORIGEN_LOCAL TRABAJO`. En GlitchTip ejecute `reference`. Cambie a GoodSentry y ejecute `candidate`. Envíe una ocurrencia del SDK con la release predeterminada y ejecute `same-release`. Vuelva a GlitchTip y ejecute `return`. Envíe una ocurrencia con `GOODSENTRY_FIXTURE_RELEASE=goodsentry-reference-fixture@2` y ejecute `reopened`. El script admite `PLAYWRIGHT_CORE_PATH` y `GOODSENTRY_TEST_CHROMIUM` para instalaciones existentes.
