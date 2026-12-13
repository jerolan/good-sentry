# Resolver por entorno más de 50 incidencias abiertas

**Contrato documentado.** La [ruta del proyecto en 7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L509) acepta filtros de selección al cambiar el estado sin indicar IDs. Este ensayo amplía el [caso sin filtros](issue-status-producer-evidence.md).

**Observado el 13 de diciembre de 2026 UTC.** GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió un PUT con `?environment=absent&environment=reference-test`. De 51 incidencias coincidentes resolvió 50 y dejó una tarea pendiente. La incidencia 2 de qa quedó abierta. GoodSentry en `234fbe7d` dejó la tarea de la referencia sin completar.

**Verificado en desarrollo.** Ejecutar [el ensayo](issue-status-continuation.sh) con `GOODSENTRY_TEST_STATUS_ENVIRONMENT=1` y la opción indicada antes de la subred libre. El control omite la variable. Cada recorrido alternó un solo escritor sobre la misma PostgreSQL 18.7, URL y DSN. Sentry Go 0.50.0 (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`) generó las incidencias y una captura posterior. El [cliente REST](issue-status-continuation.py) reabrió una incidencia del lote inicial y comprobó la lista completa y la correspondencia entre eventos e incidencias.

| Recorrido | Imagen de GoodSentry | Evento pendiente | Evento de qa | Evento posterior |
| --- | --- | --- | --- | --- |
| Referencia → GoodSentry | `sha256:50bfb9a19ad11eb8b435129b78c4cbbe096321ee3946908b7050e16ed2754e94` | `18fdbbb524da41139b07621daa459623` | `92cd47be513d4712bdca02b00cac0e12` | `ef817b1512b740569e8c95d50dd014d7` |
| GoodSentry → referencia (`--send`) | `sha256:93578dbef173524f9bea707eb9fde9c083497b841e63cb75a706d7247ec00b6e` | `a191735c7ee3465d8e9aa88281f87812` | `a3ac091a9f4c4ff7b8b4cdef3b52f073` | `1120f2d090fd479d855aae40bc06be7a` |
| GoodSentry sin reinicio (`--self`) | `sha256:ed9ee69072ad7d50cffe87a137c1549802198c61389c0f90893e905f78e7fd29` | `5cd6f8f8820d4a9abf1f0eb90c662c52` | `8773464f9de94c72a5b37204195d953a` | `e3a59827033243279083d7f3f2e7d2ee` |
| Control sin filtro (`--self`) | `sha256:39a38299ff10bebd3815e56b4bb2db376754182866e566ad39257749e89a9933` | `5ef83baeb9594664a16b7583852d29ae` | `sin control` | `6889eb8f574b4482a43cb3d54ea47982` |

Tras consumir la tarea quedaron 50 resueltas. La reapertura, la captura posterior y el control de qa siguieron abiertos al volver a la referencia. La comprobación de solo lectura de la cola confirmó la retirada de la tarea. El recorrido sin filtro conservó las dos abiertas esperadas.

Se comprobó la resolución implícita de abiertos por entorno. GoodSentry rechazó con 403 la escritura con token de lectura y con 422 los lotes grandes de esta prueba con fecha, búsqueda o cambio a ignorado. Se verificó que esas solicitudes conservaron los estados. El lector admite tareas JSON sin comprimir de hasta 4096 bytes. Quedan pendientes otras combinaciones y tareas comprimidas.
