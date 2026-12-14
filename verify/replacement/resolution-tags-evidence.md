# Conservar la búsqueda estructurada durante la resolución de un proyecto

**Documentado.** El [PUT de proyecto](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L509) usa filtros y continúa en segundo plano tras los primeros 50 issues. En `12350530` la candidata no retomó la coincidencia pendiente del evento `9ff2e856342a45a5bc1335acfa895360`.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió 51 coincidencias y cuatro controles en batch-status con [Sentry Go 0.50.0](../reference/fixture/main.go) (blob `f11a05096f0e7b12e4934594ffa8b78f9c2f3251`). La consulta `is:unresolved level:error has:fruit color:green pears` resolvió 50. Quedaron fuera un aviso de nivel warning, una incidencia roja, otra sin la etiqueta fruit y otra sin la palabra pears. Para observar la tarea antes del relevo, la referencia usó temporalmente la interfaz asginl tras la captura.

**Candidata verificada el mismo día.** GoodSentry #406 sobre `12350530` completó el trabajo de la referencia y produjo una tarea que la referencia pudo terminar. También consumió su propia tarea sin reinicio. En cada recorrido se abrió de nuevo una de las primeras 50 incidencias. Al volver quedaron 50 resueltas y seis abiertas, los cuatro controles, la reapertura y la nueva captura. La lectura REST confirmó los eventos y sus grupos. La cola quedó sin tareas de actualización pendientes y el token de lectura recibió 403 para la escritura.

| Recorrido | Imagen local de GoodSentry | Evento pendiente | Evento posterior |
| --- | --- | --- | --- |
| Referencia a GoodSentry | `sha256:21d458c864ef628a5a4b53b3b040fb1d598c38e223e3b962feb4c675004e859e` | `a56fa828e61d458c8e8493a146a9de55` | `1c164baef1074b0d8cd3e5b2b2df11fa` |
| GoodSentry a referencia | `sha256:35357a9a26598fc7f66a95aedebc0fa1e2f3e9cdb0872e27e37ce9a8d119bd6b` | `c43d0ccb61b14536ac41b1339d9083ed` | `a841b66b987f4d1f89e09c9b386dc6b6` |
| GoodSentry sin reinicio | `sha256:43d433693b29a41166e93069e3c9b2b372255e651cc1a3b8619dcf1223b85979` | `5784b3b3b6604ea09bb99b9fbcb86c16` | `5e942c2b36ac4c52a252556f5120dbb9` |

Ejecutar `GOODSENTRY_TEST_STATUS_TAGS=1 bash verify/replacement/issue-status-continuation.sh 10.147.109.0/24` y repetir con `--send` y `--self` antes de la subred. Cada [ensayo](issue-status-continuation.py) conservó PostgreSQL 18.7, URL y DSN con un escritor por vez, esquema e historial intactos y sin DDL adicional. La compilación local usó tmpfs para temporales y caché. Quedan fuera las fechas y la búsqueda estructurada entre varios proyectos.
