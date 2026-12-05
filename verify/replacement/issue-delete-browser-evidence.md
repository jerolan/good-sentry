# #15 · Eliminar los issues seleccionados desde el listado

**Documentado.** La [ruta de borrado de GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py) marca los issues y encola su [limpieza con dependencias](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/maintenance.py). La vista fijada muestra el recuento y pide confirmar el borrado permanente.

**Referencia observada.** El 5 de diciembre de 2026 UTC, Playwright 1.58.2 abrió `/recheck-sdk/issues?project=1&query=` en GlitchTip v7.0.0 (digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`). Con los issues sintéticos `2` y `3` marcados, **Cancel** conservó ambas filas y no envió una solicitud de borrado. **Delete** luego envió solo esos IDs. La lista dejó de mostrarlos y la API respondió 404 para ambos issues y sus ocurrencias. El issue `4` siguió visible.

**Candidato verificado.** GoodSentry (imagen local `sha256:0d0079e37be87a8a29a35f1df78147086d53a17b5f982a1522bbeef6215f04d9`) mostró **Delete selected** en **Projects → proyecto → Issues**. Chromium canceló y confirmó el borrado de los issues `5` y `6`. Confirmar envió esos dos IDs; el issue `4` siguió visible con su ocurrencia, comentario y reporte. La comprobación de la fixture confirmó la eliminación de los índices, hashes, comentarios y reportes ligados a los issues borrados. Pasaron `go test ./internal/portal ./cmd/goodsentry` y la compilación acotada.

**Reversión.** GlitchTip siguió devolviendo 404 para los issues `5` y `6` y sus eventos previos. Leyó la ocurrencia `d50bbc94d9e44a53a1890db713c811c0`, capturada en GoodSentry, en el issue `4`. Un error nuevo con la huella del issue eliminado `5` se agrupó en el issue nuevo `7`, con ID de evento `88b7860c282d43f8a3b3a351b08c8b15`. Se conservó PostgreSQL 18.7 en el contenedor `07da3f17766dbfcb91f56392815bc6919f9879dd1ad9eae641ff58d2352b419e`, el origen `http://127.0.0.1:59643` y la DSN del [SDK Go 0.50.0](../reference/fixture/) (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`). Cada aplicación se detuvo antes de iniciar la otra. Se retiró la fixture al terminar.

GoodSentry confirma y aplica el borrado en una sola transacción. La vista admite hasta 50 issues y un lote de hasta 1 000 registros relacionados por tabla. Si un lote excede el límite, revierte la operación. El procesamiento en segundo plano de historiales mayores queda pendiente.

## Repetir

Use un proyecto local aislado `synthetic-backend`, una cuenta de fixture y la DSN local. Guarde de forma privada en `TRABAJO/sdk.json` el slug `org`, `dsn` y un objeto `login` con `email` y `password`. Emita una ocurrencia con cada valor de `GOODSENTRY_FIXTURE_TEXT_PROBE` en este orden: `erase-reference-east`, `erase-reference-west`, `erase-untouched`, `erase-candidate-east` y `erase-candidate-west`. Guarde un objeto con `event` e `issue` como texto por marcador en `TRABAJO/delete-proof.json`.

Ejecute [las aserciones Playwright](issue-delete-browser.mjs) con argumentos `FASE ORIGEN_LOCAL TRABAJO` en orden `reference`, `candidate` y `return`. Cada navegador cancela y confirma solo el lote de prueba correspondiente. El script admite `PLAYWRIGHT_CORE_PATH` y `GOODSENTRY_TEST_CHROMIUM` para reutilizar instalaciones.
