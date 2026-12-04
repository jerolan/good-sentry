# #15 · Retomar en GoodSentry una fusión encolada por GlitchTip

**Documentado.** [GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py) responde después de mover hasta 1 000 ocurrencias y encola [la continuación de la fusión](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/tasks.py). La [prueba anterior](project-issue-merge-batch-evidence.md) verificó la entrega en el sentido GoodSentry → GlitchTip.

**Referencia observada.** El 4 de diciembre de 2026 el proyecto de prueba tenía 1 001 ocurrencias en el issue `2` y una en el issue `3`. Una solicitud autenticada `PUT /api/0/organizations/recheck-sdk/issues/?id=2&id=3` con `{"merge":1}` devolvió HTTP 200. El listado mostró ambos issues con recuento 1 001 tras el primer lote. GlitchTip creó la fila `23c8b4d7-47f4-401f-ae80-a7fa99d06311` en `db_queuedtask`, estado `QUEUED`, cola `default` y sin clave de unicidad. El JSON fijó la selección `[2,3]` y el destino `3`; el filtro de proyecto vino vacío. Para observar la entrega, se usó temporalmente la interfaz `asginl` de Granian en el contenedor local de referencia. El servidor mantuvo la API y el productor de la tarea, con el consumidor de lifespan detenido. Imagen fijada `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`.

**Candidato verificado.** GoodSentry retomó esa fila de la misma PostgreSQL, movió la última ocurrencia y retiró la tarea en la misma transacción. Solo quedó el issue `3`, con 1 002 ocurrencias y los hashes `7673b97da981d3b38f1b943aadff7785` y `d1fbbd94a7b726662eb4ea8977919a39`. Se pudo consultar el evento original del origen y dos muestras del historial preparado. GoodSentry capturó una nueva recurrencia y GlitchTip pudo leerla al volver. Imagen local `sha256:252a554adae2ac1916dae56ee1b799597a9a2fe822f7cede59e548041bd34ce5`. Pasó `go test -mod=readonly ./...`.

| Ocurrencia SDK | Resultado |
| --- | --- |
| `9f194aff0ccf41c1b311a7961a5075e5` | Evento del origen, agrupado en `3` con el ID de servidor `01a243180b127a6b960e7a008abda10d` |
| `870883a839c84688bfb2784ab50f3d1f` | Evento original del destino, con el mismo ID de servidor `01a243180cf971f88f0e529468975f84` |
| `27571007a5ad4d41b9111a179de7affc` | Recurrencia capturada por GoodSentry, recuento 1 003 |
| `8f06e06d77f04fbfb11250de1fcdd01b` | Recurrencia capturada al volver a GlitchTip, recuento 1 004 |

Se mantuvo el mismo contenedor de PostgreSQL 18.7, URL y DSN de Sentry Go 0.50.0. El historial sintético se preparó solo en la base local. Se detuvo cada aplicación antes de arrancar la otra.

## Repetir

Use el entorno local de la [prueba por lotes](project-issue-merge-batch-evidence.md). Ejecute `python3 -B verify/replacement/project-issue-merge-batch.py FASE ORIGEN_LOCAL TRABAJO CONTENEDOR_POSTGRES`. Empiece con `reverse-seed` sobre GlitchTip. Reinicie el contenedor local de referencia con `command: ["./bin/start.sh", "--interface", "asginl"]` y `SKIP_INIT=true`. Ejecute `reverse-queue` y detenga GlitchTip. Arranque GoodSentry con la misma base y ejecute `reverse-candidate`. Detenga GoodSentry, quite el override local y vuelva a arrancar GlitchTip con su configuración normal. Ejecute `reverse-return`.

La lectura de la cola se limita a la tarea de fusión válida, sin filtros ni otros cambios, en JSON sin comprimir de hasta 1 024 bytes. Solo se procesan selecciones explícitas de hasta 50 IDs de un proyecto y hasta 1 000 ocurrencias restantes. Los trabajos de otros tipos, comprimidos o con filtros, y el piloto autenticado siguen pendientes en [#15](https://github.com/jerolan/good-sentry/issues/15).
