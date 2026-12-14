# Límite predeterminado tras descomprimir la petición

**Documentado.** La [configuración fijada](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/glitchtip/settings.py#L137) distingue 5 MiB de contenido decodificado de 15 MiB de petición. El [cliente](codec-boundaries.py) envía JSON válido con espacios dentro del objeto para ajustar su longitud sin agrandar los campos guardados. Comprueba la longitud antes de comprimir y que la petición sea menor que el límite de transporte. Se usan deflate con zlib, deflate crudo, Brotli y Zstandard.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) dio los siguientes resultados con cada una de las cuatro codificaciones, sin configurar límites en los servicios.

| Ruta | 5 242 879 bytes | 5 242 880 bytes | 5 242 881 bytes |
| --- | --- | --- | --- |
| envelope | 200 | 200 | 413 |
| store | 200 | 200 | 400 |
| security (CSP) | 201 | 201 | 400 |

**Candidata verificada el mismo día.** GoodSentry `26ca47ab` (`sha256:ad9efe7eebf93cb8819163462c83d7d58ec1ff75c4366a7535832c13521bc7c2`) leyó los 25 eventos originales y reprodujo las 36 respuestas. Cada servicio guardó 24 eventos de la matriz y uno de Sentry Go 0.50.0 (árbol de prueba `12d730d20c69e7952e8522f85f04bca38bc0d233`). Los controles fueron `dcd3a1bbaa7540abb0a2c0eaeda5284c` y `d1cad000c99540b1b794d8c2bf14aee3`. Al volver, la referencia leyó por REST autenticado los 50 ID únicos con sus títulos y una ocurrencia por issue. Los excesos no agregaron registros.

Ejecutar `bash verify/replacement/codec-boundaries.sh --default-decoded 10.147.109.0/24`. El ensayo mantuvo PostgreSQL 18.7, URL y DSN con un escritor por turno. Se obtuvo la huella `a8649cde3d25292f802368b467ff4f088f6c517505aacd1d449051b0291815cd` del esquema y las migraciones sin DDL adicional. La VM usó la compilación en caché y tmpfs para la base, los archivos temporales y la caché de compilación. La [prueba de límites configurados](codec-boundaries-evidence.md) se ejecuta sin la opción. El límite de transporte y los errores simultáneos quedan fuera de esta matriz.
La regresión con límites configurados recuperó los 98 eventos esperados sobre una segunda base desechable, sin cambios de esquema.
