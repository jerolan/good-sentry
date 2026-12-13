# Continuar una resolución de abiertos entre proyectos

**Documentado.** El [PUT de organización de 7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L495) admite buscar incidencias de varios proyectos. Este ensayo amplía la [selección síncrona](organization-filtered-status-evidence.md) para resolver más de 50 coincidencias de `is:unresolved` con proyectos explícitos.

**Referencia observada el 13 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) resolvió 50 de 51 incidencias abiertas repartidas entre batch-status y batch-status-other, con los entornos absent y reference-test. Dejó una tarea pendiente. GoodSentry en `5d5c31ef` conservó los controles pero no completó esa tarea.

**Candidata verificada en desarrollo.** La revisión de #369 sobre `5d5c31ef` conservó la selección en los dos sentidos y sin reinicio. En cada recorrido hubo una sola PostgreSQL 18.7, la misma URL, los DSN originales y un escritor a la vez. Sentry Go 0.50.0 (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`) generó los eventos. El [cliente REST](issue-status-continuation.py) contrastó la lista completa, los detalles del evento pendiente, la reapertura y la captura posterior. También comprobó que siguieran abiertas la incidencia de qa y la de batch-status-excluded, del mismo entorno que las seleccionadas. La tarea salió de la cola.

Ejecutar `GOODSENTRY_TEST_STATUS_PROJECTS=1 GOODSENTRY_TEST_STATUS_ENVIRONMENT=1 bash verify/replacement/issue-status-continuation.sh 10.147.109.0/24`. Insertar la opción de cada fila antes de la subred. Para los dos controles de proyecto omitir la primera variable y, en el último, también la segunda.

| Recorrido | Imagen de GoodSentry | Evento pendiente | Evento de proyecto excluido | Evento posterior |
| --- | --- | --- | --- | --- |
| Referencia → GoodSentry | `sha256:d2be48775db92c576fd6c91d9a5aa710b96c3161d7b40c40537555ee80563c4b` | `2381304eb78d488faf298281de554388` | `f40cd4152112454a9521dd9fd05850bd` | `8da1055a4d0d46f7b83a5278b529ead9` |
| GoodSentry → referencia (`--send`) | `sha256:fc67e13559d6fa557abf4fe2a55b2589e55943df1fb442d5b5e8aa317fde8cdf` | `186782abce84473aa7b60678c83cd0b7` | `23fca7cf43c94539997b0a1109aa21b3` | `08b5c9ce87304d4ab65a49aff347cfa8` |
| GoodSentry sin reinicio (`--self`) | `sha256:5aeb80fc75fe5b2dded245c716d172b3ac89a5beb94cc32c8e60de80786e41b6` | `29a4c36936b146d288c85ceca3336f2a` | `04854faf36cd4bd29e47f5d76e5b0464` | `3ebb4aeaf2cd48c0814b06c1b8166a99` |
| Repetición con filtros rechazados (`--self`) | `sha256:ea686ff79196322f2cb8d1592484884ae9b884bb63fcb6ccf437524d305d69d6` | `21ffc1a754dd4f5f89cb4d74e42ac6f7` | `af686f7f30854c249dc13869b1cb9de4` | `0525e1455312459ca4f0aa7ecad53be6` |
| Proyecto con entorno (`--self`) | `sha256:e07dc99458c791b330fc84c9f4d7adf01d2ee38c6e00c19c0bf4aacec831ae46` | `ae90950ea704410296525f1bf9c6dfc9` | `sin control` | `2f132349e07e40c5907dac71829766f3` |
| Proyecto sin entorno (`--self`) | `sha256:9c4533f6593facc27cf951032743f2dcd63329adade4bde36214c72548de7c99` | `d2a7f408eae24c2182a1e275eace8434` | `sin control` | `2794e5110d2d415383044386f353b9ad` |

La operación con permiso de lectura recibió 403. La candidata rechazó sin escrituras parciales los lotes grandes sin proyectos explícitos, con intervalo de fechas, con búsqueda adicional de texto o con destino ignorado. El lector exige que sigan visibles todos los proyectos de la tarea y admite el formato JSON sin comprimir de hasta 4096 bytes. Quedan pendientes otras selecciones y operaciones.

**Regresión de fusión.** El [ensayo inverso](project-issue-merge-reverse-evidence.md) con la imagen `sha256:0f8ea6fafda9b189b9f72597edce445d6af91167560f7aff75608f091b656a7c` comprobó también la selección de un proyecto que comparte el control de acceso de la cola. GoodSentry completó la fusión pendiente dejada por la referencia, retiró la tarea y recibió la recurrencia. Al volver, la referencia leyó 1003 ocurrencias en el destino y recibió la siguiente.
