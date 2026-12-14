# Resolver incidencias filtradas entre proyectos de una organización

**Documentado.** El [cambio de estado por organización](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L683) conserva los filtros en la tarea. La revisión `18f48150` no completó el evento `44f156888d06440cb8f4d735012b098b` al recibir una tarea filtrada de dos proyectos.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió incidencias en batch-status, batch-status-other y batch-status-excluded mediante [Sentry Go 0.50.0](../reference/fixture/main.go) (blob `f11a05096f0e7b12e4934594ffa8b78f9c2f3251`). La lista de organización con los dos primeros proyectos, fechas de primera aparición y `is:unresolved level:error has:fruit color:green pears` devolvió exactamente 51 IDs. El PUT resolvió 50. La referencia empleó temporalmente asginl tras la captura para observar la entrega al otro servicio.

**Candidata verificada el mismo día.** GoodSentry #408 sobre `18f48150` recibió y produjo la tarea, y también la completó sin reinicio en el tercer ensayo. Quedaron 50 resueltas y nueve abiertas. Se conservaron las dos incidencias fuera de fechas, las cuatro excluidas por búsqueda, la del tercer proyecto, una reabierta y una nueva. Al volver, la referencia confirmó los estados y los eventos. El token de lectura recibió 403. GoodSentry rechazó la selección grande sin proyectos explícitos sin modificar estados.

| Recorrido | Imagen local de GoodSentry | Evento pendiente | Evento del proyecto excluido |
| --- | --- | --- | --- |
| Referencia a GoodSentry | `sha256:d45fbb7acb93c9e666bc4e2b4e485a88770894764d7d09743beecc195d839c81` | `cefe64974a6c4a1c89df0285638616e7` | `579c15ca49ad4ac6ac890a23a7393fd0` |
| GoodSentry a referencia | `sha256:b074c25a0d2495a4cbf17cc5ee4118f90cb42b46e866d52668b7f5e5c28c9e19` | `25874c1d618e4d44b62bbe700ad89f9a` | `3b67c7cef8ac41a2b829652c56d785a1` |
| GoodSentry sin reinicio | `sha256:26d11b63b1ad6eeefbb40889f264433bff8f0f3542b15c9908254a6d70a1ff6e` | `97b0a4e1d61248a680df3e771e07f9d8` | `5ca8c673617d4dd2b76f8667e76f5de2` |

Ejecutar `GOODSENTRY_TEST_STATUS_TAGS=1 GOODSENTRY_TEST_STATUS_PROJECTS=1 GOODSENTRY_TEST_STATUS_DATES=1 bash verify/replacement/issue-status-continuation.sh 10.147.109.0/24` y repetir con `--send` y `--self` antes de la subred. Cada [ensayo](issue-status-continuation.py) mantuvo PostgreSQL 18.7, esquema e historial sin DDL adicional, URL y DSN con un escritor por vez. La compilación local usó tmpfs para temporales y caché. Se comprobó el destino resuelto con proyectos explícitos.
