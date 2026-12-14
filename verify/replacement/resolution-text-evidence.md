# Resolver una búsqueda de más de 50 incidencias en un proyecto

**Documentado.** El [PUT de issues del proyecto](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L552) aplica el primer lote y encola la continuación. En `460e415a` la candidata no retomó el evento pendiente `185ecf0a6e864f38b33aaa77a22e4f53` de una búsqueda de texto iniciada en la referencia.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió 51 coincidencias y una incidencia intercalada sin coincidencia en batch-status con [Sentry Go 0.50.0](../reference/fixture/main.go) (árbol `7397e8af0db205f3d1615e8add52ecb86ffbb2d8`). La consulta `query=is:unresolved+pears` resolvió 50 y dejó una coincidencia pendiente. Para observar la entrega, la referencia usó temporalmente la interfaz asginl tras la captura. Se reabrió una incidencia de las primeras 50 antes del relevo.

**Candidata verificada el mismo día.** En los tres ensayos de #405 sobre `460e415a`, el consumidor resolvió la coincidencia pendiente y retiró la tarea. Por REST quedaron 50 resueltas y tres abiertas, la reabierta, la que no coincidía y la nueva que también contenía pears. Se verificaron los identificadores de evento y grupo al volver. El token de lectura recibió 403 al intentar escribir.

| Productor y consumidor | Imagen local de GoodSentry | Evento pendiente | Evento sin coincidencia |
| --- | --- | --- | --- |
| Referencia a GoodSentry | `sha256:3eeb16436a90b8adc508db8c1632212ae72bfa287f29ff96ac2e442899a83acf` | `4fe8e5e11be645a9b091bd563a299f0d` | `09feb6748181428da24256c27491c465` |
| GoodSentry a referencia | `sha256:9115dfe2d3b812247d3b59a0589899e79d22c50ebb90374733b3c0e0c21d139c` | `406e0e3f8a7244feb356fff5d0af7f8d` | `2084457214044ef5aeb8ad1e722a1225` |
| GoodSentry sin reinicio | `sha256:8711b0eac2566c2d6adcbdfe8b77e90e248f8c800387cf4727df4cf7f6e1a8d2` | `3af64ff8502a450897a4cb980a5be8ea` | `202a5578b78249a48865053c6c1477a9` |

Ejecutar `GOODSENTRY_TEST_STATUS_TEXT=1 bash verify/replacement/issue-status-continuation.sh 10.147.109.0/24` y repetir con `--send` y `--self` antes de la subred. Cada [ensayo](issue-status-continuation.py) mantuvo una PostgreSQL 18.7, URL y DSN con un escritor por vez, esquema e historial de migraciones intactos y sin DDL adicional. La compilación local usó tmpfs para temporales y caché. Quedan fuera la búsqueda entre varios proyectos, los filtros de nivel, fecha y etiquetas, y las tareas comprimidas.

La regresión con varios proyectos y entorno usó sha256:75323038f57e7a29b91d8408b5c25e3e00b215e17dfc0750799b3f558fd6b020 con GOODSENTRY_TEST_STATUS_PROJECTS=1 y GOODSENTRY_TEST_STATUS_ENVIRONMENT=1 en modo --self. La referencia al volver conservó el entorno y proyecto excluidos.
