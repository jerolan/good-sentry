# Comparar operaciones de una organización

**Documentado.** La [API de grupos de spans](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/performance/api.py#L151) ofrece `GET /api/0/organizations/{organization}/span-groups/`. En GoodSentry `9436d7b6` la petición autenticada obtuvo 401.

**Referencia observada el 13 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió tres tareas en performance-check mediante [Sentry Go 0.50.0](../reference/fixture/transaction/main.go) (blob `7b25a92fe0d272a98b80a09fa0980435c8a12193`). Las tareas checkout fueron `1075e9aa70144d35bf4c32be2e2538f3` y `76a67b16fdd54e80af0fef6b8e5a953f`. La tarea inventory fue `8c6d5bce1792451892f3edb5a93a214b`. La consulta devolvió una lista vacía hasta que la referencia publicó los seis spans.

| Operación | Descripción | Cantidad | Media | P95 | Total |
| --- | --- | --- | --- | --- | --- |
| cache.get | fixture cache.get | 4 | 8 ms | 8 ms | 32 ms |
| app.render | fixture app.render | 2 | 11 ms | 12 ms | 22 ms |

**Candidata verificada el mismo día.** GoodSentry #377 sobre `9436d7b6` (`sha256:f124f1f03977ffeff75e6fcf0c6b178bd4af5f85ad94221e68cacbb886d92e0b`) y la referencia al volver sirvieron las mismas filas. Se verificaron ambos sentidos del orden por tiempo total, media y cantidad, límites de cero y uno, prefijos literales, fechas, proyecto inexistente y parámetros repetidos de proyecto. Se consultó por ID y slug. Las credenciales ausentes o insuficientes produjeron 401 y 403. Un propietario ajeno obtuvo una lista vacía. Un orden desconocido o un proyecto o límite no numérico produjo 422.

Ejecutar `VERIFY_SPAN_GROUPS=1 VERIFY_ARCHIVED_SPANS=1 bash verify/replacement/transaction-groups.sh 10.147.109.0/24`. El [cliente autenticado](transaction-groups.py) comprobó la ida y vuelta sobre el mismo volumen, PostgreSQL 18.7, URL y DSN, con un escritor por vez y sin cambios de esquema o DDL adicional. La [prueba Go](../../internal/portal/transaction_spans_test.go) incluye dos proyectos y separa descripciones de una misma operación. La detección N+1 y el recorrido del navegador siguen pendientes.
