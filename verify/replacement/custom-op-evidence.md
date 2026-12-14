# Diferenciar operaciones del SDK con el mismo nombre de transacción

**Documentado.** El [modelo de la referencia](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/performance/models.py#L15) incluye la operación en la identidad del grupo. En `0e7896f9` el lector admitía cuatro nombres de operación y el segundo envío de la prueba no incrementó los contadores.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió tres transacciones catalog de performance-check desde [Sentry Go 0.50.0](../reference/fixture/transaction/main.go) (blob `20cd1d48410e52894740065131b51200ac6eb314`). Los eventos `314524cea7f844a5aa31468c71763ac3`, `7eb94aa426d345f8aeac2a2216b2f8ee` y `a0a4511f8375484b969d193a203db375` produjeron los grupos 1, 2 y 3.

**Candidata verificada el mismo día.** GoodSentry #398 sobre `0e7896f9` (`sha256:0f5a2d45c8fa80fc6ec67b05e633b3d516bc096ac1cd532d9223b21d90db8a0c`) recibió `f45ae3b12f2744c28d7012345c643127`, `19c4d3d39f0140bfacb9100eff47af8a` y `5f7589b9f56b4d80aa229bb186fdb746`. El [cliente REST](transaction-groups.py) verificó los documentos de cada grupo y la continuidad de sus IDs, incluidos los del nuevo grupo 6 al volver a la referencia.

| Operación | ID | Inicial | GoodSentry | Vuelta | Media final | Errores finales |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| queue.process | 1 | 1 | 2 | 3 | 120 ms | 0 |
| catalog.refresh | 2 | 1 | 2 | 3 | 80 ms | 3 |
| db | 3 | 1 | 1 | 1 | 40 ms | 0 |
| worker.compact | 6 | 0 | 1 | 2 | 40 ms | 0 |

Ejecutar `VERIFY_CUSTOM_OP=1 bash verify/replacement/transaction-groups.sh 10.147.109.0/24`. Se conservaron PostgreSQL 18.7, URL y DSN, un escritor por vez y el esquema sin DDL. El contador horario llegó a nueve. El compilador local usó tmpfs para temporales y caché de Go. La prueba cubre nombres de operación explícitos, sin archivo local de spans.
