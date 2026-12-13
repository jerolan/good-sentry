# Operaciones N+1 por tarea

**Documentado.** La [API de rendimiento](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/performance/api.py#L184) expone `GET /api/0/organizations/{organization}/n-plus-one/`. La versión `794b01f5` de GoodSentry devolvía 401 con un token válido de lectura de eventos.

**Referencia observada el 13 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) archivó 24 spans en performance-check. La [prueba de Sentry Go 0.50.0](../reference/fixture/transaction/main.go) (blob `b5abcc5a8c5c8af815d16de06eac76547d3aba49`) emitió spans sintéticos `db.query` con descripción `product lookup` y duración de 2 ms. Las ejecuciones de checkout `2f84c0e18c844149a8345872da77adfa` y `210e2f9faad646cd8648833a1ef5e1b8` incluyeron siete y seis repeticiones. Inventory `897e0b7e585549de96fe6cce844e7d62` incluyó cinco. Cada tarea también llevaba dos operaciones de otros tipos.

| Umbral | Resultado ordenado por repeticiones por ejecución |
| --- | --- |
| 4,99 | checkout (6,5) e inventory (5) |
| Predeterminado y 6,49 | checkout (6,5) |
| 6,5 | Lista vacía |

**Candidata verificada el mismo día.** GoodSentry #378 sobre `794b01f5` (`sha256:55b4255623726ace54ad27cdcb285fcc16b36e4145d135f0a20dbc8c4de9708a`) y la referencia al volver coincidieron en los registros, incluidos los totales de 26 y 10 ms. El [cliente REST](transaction-groups.py) verificó filtros de proyecto, fechas, prefijos, límite y umbral, ID y slug de organización, ausencia de acceso entre propietarios y respuestas 401, 403 y 422. La [prueba Go](../../internal/portal/repeated_spans_test.go) comprueba además el umbral antes de redondear con 16 operaciones repartidas en tres ejecuciones.

Ejecutar `VERIFY_REPEATED_SPANS=1 VERIFY_ARCHIVED_SPANS=1 bash verify/replacement/transaction-groups.sh 10.147.109.0/24`. Se conservó el volumen de archivo de la referencia y una PostgreSQL 18.7 con un único escritor, URL y DSN, sin DDL adicional ni cambios de esquema. La prueba usa descripciones idénticas. La normalización de consultas con parámetros variables y la navegación del navegador siguen pendientes.
