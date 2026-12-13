# Leer grupos de transacciones de una organización

**Documentado.** La [API de rendimiento de 7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/performance/api.py#L81) permite buscar y abrir grupos. El [cliente web](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/performance/transaction-groups/transaction-groups-state.ts#L24) utiliza ese catálogo. En `b89bd36e` la consulta autenticada de GoodSentry devolvió 401.

**Referencia observada el 13 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió tres transacciones en performance-check. La [fixture Go](../reference/fixture/transaction/main.go) (blob `741ad043ad3a6947f5b331896ff6173f24f5efbb`, Sentry Go 0.50.0) emitió dos spans por transacción. Los IDs del SDK identifican los envíos. La API devuelve grupos agregados.

| Grupo | IDs del SDK | Ejecuciones | Duración media | Errores | P50 / P95 en ms |
| --- | --- | --- | --- | --- | --- |
| checkout | `9f80eb4648b44e639d7ee630ec5d1112`, `727058b45ba64e58bf6d6584401395e2` | 2 | 100 ms | 1 (50 %) | 73,47 / 114,08 |
| inventory | `84dca21dc2db4c8bbf9ac24e4455cda4` | 1 | 40 ms | 0 | 37,97 / 37,97 |

**Candidata verificada en desarrollo.** GoodSentry (#373 sobre `b89bd36e`, `sha256:4614d67e300ff1c5d271ed6377bf2a1a99b7db2a2f9cd78ba5544ff958443af7`) devolvió los documentos completos de ambos grupos por slug e ID de organización. El [cliente REST](transaction-groups.py) comparó sin redondear los percentiles, la media, el volumen por minuto, las tasas, las fechas y los demás campos de lista y detalle. Se verificaron texto sin distinguir mayúsculas, proyectos repetidos, fechas, orden por duración y recuento y navegación de ida y vuelta con páginas de un elemento. Se usó el cursor de cada sistema en el siguiente. Ambas direcciones de orden por creación devolvieron los dos registros.

Sin credenciales se recibió 401 y con un token de solo lectura de proyecto se recibió 403. Un propietario ajeno obtuvo una lista vacía y 404 en el detalle. Los parámetros inválidos de proyecto y orden produjeron 422. Al volver se repitieron las lecturas en la referencia.

Ejecutar [el ensayo](transaction-groups.sh) con `bash verify/replacement/transaction-groups.sh 10.147.109.0/24`. Se mantuvieron una PostgreSQL 18.7, la URL y el DSN, con un escritor por vez. Aquí se verificó la lectura del agregado existente. La recepción por GoodSentry, los spans almacenados, las tendencias, la detección de N+1 y la navegación visual tienen alcance propio.
