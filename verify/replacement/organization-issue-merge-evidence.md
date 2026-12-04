# #15 · Fusionar issues seleccionados desde el listado

**Documentado.** La [API de issues de GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py) acepta la fusión en el listado de una organización. El cliente Angular de la imagen fijada envía el ID numérico de la organización, los IDs de los issues seleccionados y el cuerpo `{"merge":1}`. La [fusión REST por proyecto](project-issue-merge-evidence.md) ya verificó la reagrupación de ocurrencias y hashes.

**Referencia observada.** El 4 de diciembre de 2026, Chromium abrió el listado de GlitchTip, seleccionó los issues `18` y `19` y confirmó **Merge**. La solicitud real del navegador `PUT /api/0/organizations/1/issues/?id=18&id=19` devolvió HTTP 200. El issue `19` quedó en el listado con sus datos de identidad, dos hashes y las ocurrencias fusionadas. Su nota `14` mantuvo el mismo ID y texto. La lista de notas del origen retirado devolvió `[]`; su nota no apareció en el destino. Una nueva ocurrencia volvió al destino. Imagen GlitchTip v7.0.0 `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`.

**Candidato verificado.** En la tarjeta **Issues** del proyecto, Chromium seleccionó issues `20` y `21`, abrió **Merge selected** y confirmó **Merge**. La solicitud real usó el mismo endpoint de organización y recibió HTTP 200. Tras recargar el listado quedó el issue `21`, con su título, estado y primera aparición originales. Al abrirlo, el navegador mostró su nota de investigación. Al volver a GlitchTip, la nota del destino conservó el ID `20` y el texto original. El origen retirado devolvió un listado de notas vacío. Los dos hashes y los IDs de SDK y servidor permanecieron iguales. Imagen local `sha256:12d99b961094dbaf5b7360a54e4d6284987d87084692fee8b5ff14b8fbb25c09`. Pasó `go test -mod=readonly ./...`.

| Ocurrencia SDK | Resultado |
| --- | --- |
| `359dc76ac8aa45cabb721a1ee541c93b`, `706985e5db734c6da41dfce9a11c5220` | Pasaron del issue `20` al `21` sin cambiar de ID de servidor |
| `e68216341f70460d8d1d629d7824a9f0` | Ocurrencia original del issue `21` |
| `ab811e9b18134c03a919a9053dc60772` | Recurrencia agrupada en `21` por GoodSentry |
| `433f1c13cc5c4db6b4d629c7919a47ce` | Recurrencia agrupada en `21` por GlitchTip, con recuento final de cinco |

Se conservó el contenedor de PostgreSQL 18.7, la URL y la DSN original del SDK Go 0.50.0, revisión de fixture `936c46ee5209eb33c73a9a730a73882c95cdeeea`. Se detuvo cada aplicación antes de arrancar la otra. No se copiaron datos.

## Repetir

Use el entorno de la prueba [REST por proyecto](project-issue-merge-evidence.md), con las credenciales locales de la cuenta de prueba en la clave `login` de `TRABAJO/sdk.json`. Ejecute `python3 -B verify/replacement/project-issue-merge.py FASE ORIGEN_LOCAL TRABAJO --ui` con `reference`, `candidate` y `return`. La prueba usa Playwright Core 1.58.2 y Chromium. Si la instalación está fuera del repositorio, indique su ubicación con `PLAYWRIGHT_CORE_PATH` y el binario del navegador con `GOODSENTRY_TEST_CHROMIUM`.

La fusión sigue limitada a IDs explícitos del mismo proyecto, hasta 50 issues y 1 000 ocurrencias por operación. Queda pendiente en [#15](https://github.com/jerolan/good-sentry/issues/15) el procesamiento en segundo plano de fusiones grandes y el piloto autenticado.
