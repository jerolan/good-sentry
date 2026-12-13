# Encolar una resolución de proyecto tras el primer lote

**Contrato documentado.** El [PUT de 7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L552) admite resolver los issues abiertos del proyecto sin enviar IDs. El [ensayo de recepción](issue-status-continuation-evidence.md) dejó pendiente la emisión de tareas por GoodSentry.

**Referencia observada.** El 13 de diciembre de 2026 UTC, GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) resolvió 50 de 51 issues distintos del proyecto batch-status y dejó la tarea para el restante. Con el mismo conjunto, GoodSentry en `f574752a` devolvía 422.

**Candidato verificado.** El [ensayo](issue-status-continuation.sh) probó tres recorridos con el mismo código y compilaciones aisladas. En cada uno Sentry Go 0.50.0 (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`) generó las 51 incidencias. Se reabrió la 51 después de la respuesta inicial. La [lectura REST](issue-status-continuation.py) comprobó todas las filas, el ID del evento pendiente, la reapertura y una captura posterior. Se usaron una PostgreSQL 18.7, URL y DSN por recorrido y un solo escritor a la vez.

| Recorrido | Imagen de la candidata | Evento pendiente | Evento posterior |
| --- | --- | --- | --- |
| `--send`, GoodSentry entrega a la referencia | `sha256:5382e3b76060742be8954de3c69bb6238fd60baecaaf6b81e9eefd5291b50ff3` | `a813d9c2528142a499a6d661c95811da` | `2f50664c462d4daba8204b97903453e8` |
| `--self`, GoodSentry termina sin reinicio | `sha256:b9fb80a496daa1370fd1f958697184bfc33c697e2e669c1ae283a10aab45653d` | `f31a0ebdd7c24892b9b8eba27b3097f1` | `bec2c7ad5b8546f4844e205f01d20420` |
| Sin opción, la referencia entrega a GoodSentry | `sha256:acba0595bc86535190734bbac2bfa8949ea3a748681563b5a67be725a2fbee13` | `d2aba7d45d154dc3b72f8d41d4974de8` | `f75a78a73e48437ab88cf54a27f4c942` |

Cada consumidor completó la resolución pendiente. Quedaron 50 resueltos y dos abiertos, incluida la reapertura. La consulta de solo lectura a PostgreSQL comprobó que la tarea salió de la cola. El primer lote y la tarea de GoodSentry se escriben en una transacción. La elección de IDs del primer lote puede variar entre servicios.

La emisión comprobada es una resolución de abiertos sin filtros adicionales. Un token de lectura recibió 403. La candidata rechazó sin cambios parciales el lote de 51 con entorno y el cambio a ignorado. La lectura de resoluciones simples admite tareas JSON sin comprimir de hasta 4 096 bytes y la de fusiones sigue limitada a 1 024. Quedan por probar más lotes, otros destinos, filtros y tareas comprimidas.
