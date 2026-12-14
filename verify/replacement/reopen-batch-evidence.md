# Reabrir incidencias por estado y entorno en lotes de más de 50

**Documentado.** El [PUT del proyecto](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L509) conserva el estado previo en la consulta de la tarea. En `5644e9ce` GoodSentry dejó pendiente el evento `19176fc779964582a64cd753a0cb2786` tras la sustitución.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió las capturas de [Sentry Go 0.50.0](../reference/fixture/main.go) (árbol `78a1feae90a18a41e206c009fe13bad365817ded`). Se prepararon incidencias resueltas en batch-status o ignoradas en batch-status, batch-status-other y batch-status-excluded. Se pidió `unresolved` para `status=resolved` en el proyecto y `query=is:ignored` en los primeros dos proyectos de la organización. Con filtro de entorno, el PUT reabrió 50 de 51 y dejó una tarea. Para observar la entrega a GoodSentry la referencia ejecutó temporalmente asginl después de las capturas.

**Candidata verificada el mismo día.** GoodSentry #413 sobre `5644e9ce` completó la tarea de la referencia, produjo una que la referencia completó al volver y consumió la propia sin reiniciar. El token de lectura recibió 403. GoodSentry rechazó una selección grande sin proyectos explícitos en la organización. Al volver, las listas confirmaron 50 abiertas tras deshacer manualmente uno de los primeros 50 cambios. Se conservaron el estado de esa incidencia, el de la captura posterior, el entorno qa y, donde correspondía, el tercer proyecto. Se consultaron sus eventos y el pendiente por ID.

| Alcance | Recorrido | Imagen local | Evento pendiente | Evento de qa |
| --- | --- | --- | --- | --- |
| Proyecto | Referencia a GoodSentry | `sha256:c4a9e94d61d13f163a686055944874d91544a207be88a6cccdfb1821461e214c` | `812ae021069440fdbf14416d94b19e9b` | `9405113913c24b5abde2314d11c7c7ec` |
| Organización | Referencia a GoodSentry | `sha256:cf652c242fa93d063562d072c2064cda77695e2135f52d6712f3c63e91f75a2e` | `84cb68f8aea149edb88f5f967a9b73d0` | `0f41eb6feae94f8b91c7877566b2cb61` |
| Proyecto | GoodSentry a referencia | `sha256:ed2a62c681c10e716f8ef57bb5408437de5e69182beb6485bcdda9709e660c18` | `7508afd63a2c4e3195e8938261f4b7c0` | `27cfb9b7700f4ab08dcb10d52dffdecd` |
| Organización | GoodSentry a referencia | `sha256:6fbf88da1e6a5d5a675ce44ee504e2f1282dbbaa48582e09ac0b28998c65cd38` | `bef3db8de8b54d03b0804aabd7a0c077` | `bcc75ff71e7a4b67b43f7c1cf4cd9184` |
| Proyecto | GoodSentry sin reinicio | `sha256:ec41d01cd62f79b5a99260b88f1dd322e8100aa2af0c22fc458995c3bd26de59` | `5a24850514cd45bf9c5d13a48107e4f2` | `0db6643074704eeab873f47310681e8f` |
| Organización | GoodSentry sin reinicio | `sha256:c4dd60428beb6dcc05564eda8ea3a082f782d324e7ab360ce98ba98370789794` | `042def9727d54b148cff9d3c507b471e` | `3d62d87df1ef4786bab35abdb6a4b37c` |

Ejecutar `GOODSENTRY_TEST_REOPEN_FROM=resolved GOODSENTRY_TEST_STATUS_ENVIRONMENT=1 bash verify/replacement/issue-status-continuation.sh 10.147.109.0/24` y repetir con `--send` y `--self` antes de la subred. Para la organización, sustituir `GOODSENTRY_TEST_REOPEN_FROM=resolved` por `GOODSENTRY_TEST_REOPEN_FROM=ignored GOODSENTRY_TEST_STATUS_PROJECTS=1`. Cada [ensayo](issue-status-continuation.py) alternó un escritor a la vez sobre PostgreSQL 18.7 con el mismo esquema e historial, URL y DSN, sin DDL adicional. La compilación local usó tmpfs para temporales y caché. Esta evidencia cubre la API. El navegador se evalúa por separado.
