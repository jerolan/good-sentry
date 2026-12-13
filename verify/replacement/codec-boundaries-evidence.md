# Límites configurados de peticiones comprimidas

**Documentado.** La [configuración de 7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/glitchtip/settings.py) distingue el tamaño de la petición y el contenido decodificado. Este ensayo amplía la [prueba anterior de gzip](ingest-configured-limits-evidence.md).

**Referencia observada el 13 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió peticiones válidas con deflate envuelto en zlib, deflate crudo, Brotli y Zstandard. Se fijaron límites locales de 3500 bytes de petición y 8192 de contenido decodificado. El [cliente HTTP](codec-boundaries.py) midió los bytes antes de enviar, variando una dimensión por vez y manteniendo la otra bajo su límite. Los cuatro formatos dieron los mismos resultados.

| Ruta | Petición de 3499, 3500 y 3501 bytes | Contenido de 8191, 8192 y 8193 bytes |
| --- | --- | --- |
| envelope | 200, 200, 413 | 200, 200, 413 |
| store | 200, 200, 413 | 200, 200, 400 |
| security (CSP) | 201, 201, 413 | 201, 201, 400 |

**Candidata verificada en desarrollo.** GoodSentry `46801993` (`sha256:791f470c6a0b48de3c1fe2c3432515a70c0cd90a20fabcef98823e76fb6404f0`) coincidió en los 72 resultados. Cada servicio guardó 48 eventos de la matriz y un control de Sentry Go 0.50.0 (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`). Se consultaron por REST autenticado los títulos, recuentos e IDs del proyecto codec-check. GoodSentry leyó los 49 eventos previos y la referencia leyó los 98 al volver. Cada incidencia tuvo una sola ocurrencia. Ningún exceso agregó registros.

| Ejemplo | Referencia | GoodSentry |
| --- | --- | --- |
| Control del SDK | `62c7cde4bd2a4c6fadb4d35e2dc05388` | `9b6ca689188245e882419e9f1affd13c` |
| Zstandard en el límite de petición de envelope | `194e80e221795e2c8a977918d2e3b139` | `fa779650662a51b89f08a23a7729a603` |
| Zstandard en el límite de petición de store | `11a26b3f9b8b5fcd89a41cf408266a37` | `adeb0b79baa85a1b9717b433fe1bc3e0` |
| Zstandard en el límite de petición de CSP | `ca2208091d134204b77091bc6d8008aa` | `d1a57c3ce51b46feace662552a97ed49` |

Ejecutar [el ensayo](codec-boundaries.sh) con `bash verify/replacement/codec-boundaries.sh 10.147.109.0/24` en una subred libre. Alterna un único escritor con una PostgreSQL 18.7, la misma URL y DSN. Los umbrales elegidos permiten obtener las tres longitudes exactas con el compresor de la prueba. Quedan fuera de esta medición los tamaños predeterminados, los flujos dañados y los errores simultáneos.
