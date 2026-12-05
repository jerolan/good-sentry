# #29 · Escribir un lote pequeño de errores en el archivo local de fixture

**Documentado.** El [lector de GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/cold_storage.py) usa el archivo diario por organización. Encuentra ocurrencias por UUIDv7 de servidor y consulta la más reciente por ID descendente.

**Referencia observada.** El 5 de diciembre de 2026 UTC, GlitchTip v7.0.0 (digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) recibió el evento de control `99db94e6dc01425f80cf1b36b5c4be47` del SDK Go 0.50.0. GoodSentry recibió tres eventos sintéticos en el issue `2` por esa misma DSN. La consulta autenticada de cada ocurrencia confirmó el ID y el frame `captureSyntheticException`.

**Candidato verificado.** El [binario de fixture](error-archive-fixture/main.go) recibió las tres filas en orden de captura y publicó un único `cold_storage/issue_events_issueevent/org_1/20261205.parquet` con la más reciente primero. Se ejecutó con ambas aplicaciones detenidas y en un contenedor sin red. Un reintento ordinario devolvió archivo existente. El SHA-256 siguió siendo `030b69a202ae384e17007e8a45a7a65568ab6ef5e4610e707a9ba1ee61c036ec`. La [prueba Go](../../internal/errorarchive/write_test.go) comprueba el orden del archivo y que el escritor no reordene el lote del llamador. GoodSentry abrió la ocurrencia más reciente con la [prueba Playwright](issue-archive-browser.mjs).

**Reversión.** GlitchTip leyó cada fila por UUIDv7 con el mismo ID del SDK, mensaje y stack después de retirar solo las tres filas activas de la fixture. La consulta `latest` y la pantalla de issue eligieron la primera fila de este orden físico, comprobado también con DuckDB:

| UUIDv7 de servidor | ID del SDK |
| --- | --- |
| `01a243fff32f770184a3816f6dd13783` | `860cec3de69942f09dbb45aee6acbea4` |
| `01a243fff2a77a7bbf4e759e273df3e0` | `80a9c546604c49ca8c1838d8da5ee0b2` |
| `01a243fff2107b87976583c9fc264a9d` | `a06811aff5b349d9a076948a4e2d5626` |

Se conservaron PostgreSQL 18.7 (contenedor `e7fea81ca1fc6881535c5536964c921263d964b01404b4431e2b6125f53c89c0`), el volumen, el origen `http://127.0.0.1:50121` y la DSN original ([árbol de la fixture Go `936c46ee5209eb33c73a9a730a73882c95cdeeea`](../reference/fixture/)). Se detuvo cada aplicación antes de iniciar la siguiente y se retiró la fixture al terminar. El checksum seguía igual después de las lecturas.

El escritor acepta hasta 16 ocurrencias de una organización y un día UTC de recepción, con 1 MiB de JSON en total. El servidor de Railway sigue compilándose sin el binario de fixture. Quedan pendientes las escrituras programadas, la retención y los archivos en varios fragmentos.

## Repetir

Siga la [preparación de la fixture de una ocurrencia](error-archive-write-evidence.md#repetir). Envíe tres errores sintéticos del SDK a GoodSentry en el mismo issue con esa misma DSN. Consulte sus filas por separado con [input.sql](error-archive-fixture/input.sql) y envíe un arreglo JSON de las tres filas al binario con `--local-synthetic-fixture`. Conserve el checksum durante un reintento. Guarde de manera privada `TRABAJO/batch-proof.json` como un arreglo de objetos con las claves de texto `issue`, `sdkEvent` y `serverEvent` junto al `sdk.json` de la fixture. Después del regreso a GlitchTip, ejecute [la verificación de cada ID y de la última ocurrencia](error-archive-batch-readback.py) con `python3 -B verify/replacement/error-archive-batch-readback.py ORIGEN_LOCAL TRABAJO`.
