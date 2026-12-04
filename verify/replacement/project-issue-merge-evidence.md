# #15 · Fusionar issues seleccionados de un proyecto

**Documentado.** La [API de issues de GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py) acepta `PUT /api/0/projects/{organization}/{project}/issues/?id={source}&id={target}` con `{"merge":true}`. Para issues del mismo proyecto, el ID mayor es el destino. El lote inicial mueve los hashes y las ocurrencias, suma las ocurrencias movidas al destino y retira el origen del listado activo.

**Referencia observada.** El 4 de diciembre de 2026, GlitchTip v7.0.0, digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`, fusionó el issue `10` en el `11` y respondió HTTP 200 con `merge: 1`. El destino conservó el título, estado y primera ocurrencia. Las tres ocurrencias iniciales y los dos hashes quedaron en el destino. El reenvío de la operación mantuvo el recuento y la recurrencia `ff0f0a3dc7d745ef840dcef624cad8c1` elevó el recuento a cuatro.

**Candidato verificado.** La imagen local `sha256:1a9227898addca4cc94da3bfadb04ff46cd780d85600d017c5c6ab2f12d70bc3` fusionó el issue `12` en el `13` con la misma solicitud, respuesta, selección de destino y efecto. La repetición conservó los recuentos. GoodSentry y GlitchTip devolvieron ambas claves de agrupación `7dfd017a88bd792646d9ad0b634ea814` y `df26982947be91d8ee337b912a2d0465`. GlitchTip leyó las cuatro ocurrencias previas y agrupó una nueva en el mismo issue al volver. Pasó `go test -mod=readonly ./...`.

| Ocurrencia SDK | Resultado |
| --- | --- |
| `ad3c122236cb451ba03081a74cc99c95`, `02a156a818d1429f81bacda812d665d6` | Movidas de `12` a `13` con su ID de servidor original |
| `2c10abc850c645bf9869d717a1706544` | Ocurrencia original del destino `13` |
| `775573994f9a4734b41144aa7ab53d8e` | Recurrencia agrupada en `13` por GoodSentry |
| `1490fee4730847839b69b81bedaf0466` | Recurrencia agrupada en `13` por GlitchTip, con recuento final de cinco |

Se usó el mismo contenedor de PostgreSQL 18.7, URL y DSN del SDK Go 0.50.0. La revisión de la fixture Go es `936c46ee5209eb33c73a9a730a73882c95cdeeea`. Se detuvo cada aplicación antes de arrancar la otra. No se copiaron registros entre servicios.

## Repetir

Use la [fixture Go](../reference/fixture/) compilada como `TRABAJO/sdk` y un archivo privado `TRABAJO/sdk.json` con `org`, `dsn` y `token`. Use el proyecto local `synthetic-backend` y un token de fixture con `event:read` y `event:write`. Ejecute `python3 -B verify/replacement/project-issue-merge.py FASE ORIGEN_LOCAL TRABAJO` con `reference`, `candidate` y `return` mientras alterna las aplicaciones.

La ruta verificada acepta hasta 50 IDs explícitos y mueve hasta 1 000 ocurrencias en una sola transacción. Quedan pendientes en [#15](https://github.com/jerolan/good-sentry/issues/15) la fusión desde la vista de organización, el procesamiento en segundo plano de fusiones grandes y el piloto autenticado.
