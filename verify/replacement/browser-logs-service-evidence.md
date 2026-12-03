# Selección de servicio en el navegador de logs

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). Chromium mostró el catálogo y verificó seleccionar un servicio y limpiarlo sin perder otros filtros. El listado de GoodSentry e298cbbfacef57e6b09aad2b075435b8a0f4c84b carecía de ese control.
- GoodSentry sha256:ecaabbef07b4dbbb8bb5ff148facce4f67d40648478080d391d887a72447bf11 conservó el servicio al recargar, mostró el catálogo vacío y mantuvo los registros visibles cuando la prueba simuló un HTTP 503 del catálogo. Se verificaron servicio, nivel y búsqueda combinados.
- Ambas aplicaciones leyeron registros anteriores y nuevos en la misma PostgreSQL y URL después de enviar datos por el mismo DSN. Chromium y smoke nativo usaron la imagen compacta local. La CI usó el Dockerfile estándar.
