# Filtros REST de nivel para las estadísticas horarias de logs

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). La base GoodSentry `30730e99b09e27003acc974a4bf90a0a7876230d` devolvió HTTP 422 para un filtro de nivel válido y devolvió la selección predeterminada con la misma credencial.
- La referencia aplicó niveles repetidos sin distinguir mayúsculas, reconoció `warning` como `warn` e ignoró nombres desconocidos. Cuando ninguno se reconoció, devolvió la selección predeterminada. Se comprobó la intersección con el proyecto y el resultado vacío para niveles sin registros.
- GoodSentry `sha256:dfb35ba0e8807ede5b426664f45d546314ffbfbb57db768754a2fd72fd2da277` devolvió las mismas series e incluyó otro aviso en el proyecto seleccionado. GlitchTip devolvió los mismos conteos después del intercambio. La prueba conservó una PostgreSQL, URL y DSN, con un escritor a la vez. Pasaron Go, análisis estático y smoke nativo.
