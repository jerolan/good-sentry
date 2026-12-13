# Continuar tareas del SDK en la misma base

**Documentado.** La [API de rendimiento de la versión fijada](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/performance/api.py#L81) expone los grupos y sus detalles. Los [modelos de almacenamiento](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/performance/models.py) distinguen grupos y spans en espera. En `b4a1b453` la lista de GoodSentry siguió mostrando tres ejecuciones tras enviar tres adicionales.

**Referencia observada el 13 de diciembre de 2026 UTC.** GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió tres tareas en performance-check mediante [Sentry Go 0.50.0](../reference/fixture/transaction/main.go) (blob `bf9f13aa71922b7741b4e7942c261311bd44ad8e`). Se enviaron dos spans de 8 ms por tarea, uno de caché y otro de renderizado. La consulta inmediata de spans devolvió listas vacías. Con el archivo habilitado se observaron seis entradas en espera.

**Candidata verificada en desarrollo el mismo día.** Se ejecutó #374 sobre `b4a1b453` con el [ensayo de sustitución](transaction-groups.sh) y el [cliente autenticado](transaction-groups.py). Cada ejecución conservó su PostgreSQL 18.7, URL y DSN. Se detuvo el escritor antes de arrancar el siguiente. El esquema y el historial de migraciones conservaron su huella y no se registró DDL adicional durante el relevo.

| Escritor | checkout, ejecuciones y media | fulfillment, ejecuciones y media | Total con inventory | Spans en espera con archivo |
| --- | --- | --- | --- | --- |
| Referencia | 2 a 100 ms | Ausente | 3 | 6 |
| GoodSentry | 3 a 106,67 ms | 2 a 60 ms | 6 | 12 |
| Referencia al volver | 4 a 110 ms | 4 a 60 ms | 9 | 18 |

La referencia recuperó los documentos completos de GoodSentry antes de volver a escribir. Se conservaron los identificadores, la primera fecha y el registro de inventory de 40 ms. Al final checkout tenía un error (25 %) y P50/P95 de 114,08 ms. Fulfillment tenía dos errores (50 %) y P50/P95 de 37,97 y 73,47 ms. Se contrastaron los contadores horarios y los documentos públicos de lista y detalle.

- `bash verify/replacement/transaction-groups.sh 10.147.109.0/24` produjo la imagen `sha256:cacb85f51794a60248974bfd932d67960fe327d3bf794327b4a044dddded0671`. El SDK emitió `86c5dc8a262443bc95729b0221d530fd` para checkout y `dcc54d8bacb74a4da53556d67d1ab5de` y `cd28bae2fb7b44a4822ea78b13c3232e` para fulfillment. No se acumularon spans en espera.
- `GLITCHTIP_ENABLE_DUCKDB=True bash verify/replacement/transaction-groups.sh 10.147.109.0/24` produjo la imagen `sha256:a9fcf4488ee08584458cf0f6bd942fdeda8120aa7dff9e7a8009a2d056822d19`. Los 18 spans tenían identificadores distintos y se comprobó su duración, operación y descripción.

El alcance cubre tareas `task` con tiempos ISO del SDK Go y estados `ok` e `internal_error`. Quedan por verificar otras operaciones, la normalización de descripciones, la publicación en archivo, el desglose público, las tendencias y N+1.
