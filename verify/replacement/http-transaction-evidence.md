# Transacciones HTTP por ruta y método

**Documentado.** El [contrato de los grupos](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/performance/models.py) incluye operación y método. El [caso de ingesta HTTP](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/performance/tests/test_ingest.py) utiliza `http.server` y `request.method`. En `32da8362` las tres transacciones nuevas no aumentaron los contadores.

**Referencia observada el 13 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió de [Sentry Go 0.50.0](../reference/fixture/transaction/main.go) (blob `6eef29c940306db084c709a0736d83f3d331f059`) dos GET y un POST fallido en performance-check. La ruta `/items/{id}` apareció en los grupos 1 y 2 aunque la URL del ejemplo terminara en 42. Los eventos iniciales fueron `07d1faf26ec444488069e2bd6a55b597`, `64150121a17e498295779b77eea457fc` y `446ddf7e2ecb4e70a375deffe6226184`.

**Candidata verificada el mismo día.** GoodSentry #386 sobre `32da8362` (`sha256:a697671094cc5513a418ad43e5a6894e9ccf099b33aa884a4b9e570049895f7f`) recibió GET `7030341dbe8841c2bc9b220634ab7e50`, POST `51815126231b4167825b9c69b4c85ebd` y PUT `e9648b119c514201bbb6f51c74e4f255`. El [cliente REST](transaction-groups.py) comparó el listado antes de cada escritura con el resultado anterior y abrió cada detalle por ID. Verificó respuestas 401 y 403 y un listado vacío para otra organización.

| Método e ID | Inicial | GoodSentry | Al volver | Errores finales | Media final |
| --- | ---: | ---: | ---: | ---: | ---: |
| GET 1 | 2 | 3 | 4 | 0 | 100 ms |
| POST 2 | 1 | 2 | 3 | 3 | 80 ms |
| PUT 5 | 0 | 1 | 2 | 0 | 40 ms |

Ejecutar `VERIFY_HTTP_TRANSACTIONS=1 bash verify/replacement/transaction-groups.sh 10.147.109.0/24`. Se mantuvieron PostgreSQL 18.7, URL y DSN, con un escritor por vez y sin DDL. El contador horario acumuló nueve transacciones. Este ensayo usa marcas de tiempo RFC 3339 y no activa el archivo local de spans.
