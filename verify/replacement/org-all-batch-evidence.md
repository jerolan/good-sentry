# Resolver incidencias filtradas sin enumerar los proyectos

**Documentado.** El [PUT de organización](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L495) acepta filtros por estado y entorno. En `08ef1a58`, GoodSentry dejó sin procesar la tarea del evento `c502043e620046c69dc7bc656b2209a5`. La referencia había guardado un valor nulo explícito en el campo `project` del filtro.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió 51 incidencias distintas entre `batch-status` y `batch-status-other` mediante [Sentry Go 0.50.0](../reference/fixture/main.go) (árbol `12d730d20c69e7952e8522f85f04bca38bc0d233`). El PUT con `query=is:unresolved` y entornos `absent` y `reference-test` resolvió 50 sin indicar proyectos y dejó una tarea pendiente. Un token de solo lectura recibió HTTP 403.

**Candidata verificada el mismo día.** GoodSentry #424 sobre `08ef1a58` comprobó la organización y la pertenencia del usuario al procesar la tarea. Al crear su propia tarea conservó los proyectos visibles bloqueados durante la selección inicial. Las [pruebas Go](../../internal/portal/issue_resolution_queue_test.go) distinguen el valor nulo del campo ausente y de la lista vacía, ambos rechazados.

| Quién inició y completó la tarea | ID del evento pendiente comprobado por REST | Imagen de GoodSentry |
| --- | --- | --- |
| GlitchTip y después GoodSentry | `3a5a0bedef8e4a459840864028cc8286` | `sha256:6d9c56d36fd899f5abba9fa4983da6a6da3eb028dea7e15beb6e1f1b5f56b7ba` |
| GoodSentry y después GlitchTip | `cec7cccf10f04952bd3029775b11d6d9` | `sha256:df85a4c099f841f754160c10a35599869678fe0958a0adcec98b835e4409bc0e` |
| GoodSentry sin reiniciar | `81681d3b9ff84ee08270b930120ce474` | `sha256:f606f4ec5d79a8c7fac7902b1486541f473f9adb1819f2390d394eaffedaa222` |
| GoodSentry con dos proyectos explícitos | `80305d70b9c54290b9db83a394283f74` | `sha256:0bc70df1f83fb08ca3f31aaec971b2bd3824c41fbb450887bff66564638df15b` |

En las tres ejecuciones sin proyectos explícitos, los [controles REST](issue-status-continuation.py) confirmaron que permanecieron abiertas la incidencia reabierta manualmente, la captura posterior, dos incidencias de `qa` y una de otra organización con el mismo entorno seleccionado. La cuarta ejecución conservó una incidencia del entorno seleccionado en el tercer proyecto excluido.

Ejecutar `GOODSENTRY_TEST_ORG_ALL=1 GOODSENTRY_TEST_STATUS_PROJECTS=1 GOODSENTRY_TEST_STATUS_ENVIRONMENT=1 bash verify/replacement/issue-status-continuation.sh 10.147.109.0/24`. Repetir con `--send` y `--self` antes de la subred. Repetir `--self` sin `GOODSENTRY_TEST_ORG_ALL` para el control explícito. Cada ensayo utilizó un PostgreSQL 18.7 (`sha256:64c8b0d31e4ab6ea665e8426ea406a94bf52de3c05b3a4a8bf713704eefa9328`) inicializado por la referencia con migraciones comprobadas. Se mantuvieron la misma base, URL y DSN y un escritor a la vez. La referencia inició solo la API para dejar la tarea pendiente al entregarla a la candidata. Se verificó la continuidad del esquema y del historial de migraciones sin DDL adicional. El ensayo local usó tmpfs para temporales y caché de compilación y para el volumen desechable de PostgreSQL.
