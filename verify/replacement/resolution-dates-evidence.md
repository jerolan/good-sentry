# Conservar el intervalo de primera aparición en los siguientes lotes

**Documentado.** Los [filtros de primera aparición](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/services.py#L59) incluyen ambos extremos. El [PUT de proyecto](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L509) continúa en segundo plano después de las primeras 50 incidencias. En `c8974c9a` no se completó el evento pendiente `baca89f538b0414db9eda91275ecbc61` tras comprobar 51 coincidencias por GET.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió 53 incidencias distintas en batch-status con [Sentry Go 0.50.0](../reference/fixture/main.go) (blob `f11a05096f0e7b12e4934594ffa8b78f9c2f3251`). En un primer ensayo se tomó el final directamente del listado. El listado mostraba .779Z para un instante .779698Z, por lo que la selección real solo incluía 50. Se descartó esa medición. El [ensayo corregido](issue-status-continuation.py) cubre el último milisegundo completo y confirma por GET los 51 IDs antes del PUT. La referencia en modo asginl dejó 50 resueltos y una tarea para el relevo.

**Candidata verificada el mismo día.** En #407 sobre `c8974c9a`, cada consumidor completó la tarea y la referencia al volver confirmó los eventos y estados. Quedaron 50 resueltas y cuatro abiertas, una anterior y otra posterior al intervalo, una reabierta y la captura nueva. Una credencial de lectura recibió 403.

| Recorrido | Imagen local de GoodSentry | Intervalo UTC del día 14 | Evento pendiente |
| --- | --- | --- | --- |
| Referencia a GoodSentry | `sha256:13899018455a5f346552aa767c5ed9dd716369c285140cb268cdf66c3e861198` | 07:17:18.961 a 07:17:34.447999 | `e93bb288dd1b4ab7a0637015c4c6883b` |
| GoodSentry a referencia | `sha256:8bf8ed0cf0eb121f3e845ea65ba24c46dd7fede877cfe4bb3f78e627c435a4de` | 07:18:21.453 a 07:18:36.536999 | `2b9d306e5f9243ce97cdae184d2948f8` |
| GoodSentry sin reinicio | `sha256:54421e30719185e3cc4f3cc7db09ed1a136e06b8876eb6fab623ef45a75fcf79` | 07:19:15.953 a 07:19:31.246999 | `7e5ac00be4ca43a389529d5e23d575ed` |

Ejecutar `GOODSENTRY_TEST_STATUS_DATES=1 bash verify/replacement/issue-status-continuation.sh 10.147.109.0/24` y repetir con `--send` y `--self` antes de la subred. Se conservó PostgreSQL 18.7, esquema e historial de migraciones sin DDL, URL y DSN con un escritor por turno. La compilación local usó tmpfs para temporales y caché. La prueba cubre fechas absolutas de un proyecto.
