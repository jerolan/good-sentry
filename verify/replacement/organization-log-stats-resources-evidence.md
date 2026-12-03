# Filtros de servicio y entorno para estadísticas horarias de logs

- Referencia autohospedada GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). La base GoodSentry `a328a7776386f6a5c0d3a488d046b94d09742d91` devolvió HTTP 422 para un servicio válido mientras seguía leyendo las estadísticas por proyecto y nivel.
- La prueba enfocada comprobó valores repetidos en ambas dimensiones, intersección de servicio, entorno, proyecto y nivel, diferencias de mayúsculas en los valores elegidos y selecciones vacías. Se conservaron los buckets del esquema compartido.
- GoodSentry `sha256:3521560f38c0759e31ac3bb148a563a30705b7b2bbda8a0fe4ed3c01353ae7ab` agregó un aviso con el DSN original. GlitchTip devolvió las mismas series para los filtros al volver a tomar el servicio en la misma PostgreSQL y URL. Pasaron Go, análisis estático y smoke nativo.
- Quedan por verificar los límites explícitos de fechas de este endpoint y otros flujos de logs en #22.
