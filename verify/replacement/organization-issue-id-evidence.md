# Selección REST de issues de una organización por ID

- Referencia self-hosted GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md).
- Base de la prueba roja `ef5477ef81edebda2fb1ee692a648b56630b204e`. GoodSentry devolvió HTTP 422 al recibir un `id` numérico válido.
- Ruta pública `GET /api/0/organizations/{organization}/issues/` con slug e ID de organización. Los IDs válidos se combinan por unión, sin filas duplicadas. Se comprueban IDs ausentes, valores no numéricos o vacíos, alcance de organización y permisos de lectura de eventos.
- La selección se intersecta con proyecto, entorno, consulta estructurada y orden. Un UUID de evento conserva la selección por ID, incluso si queda sin resultados. Un short ID válido reconocido con `shortIdLookup=1` tiene precedencia sobre la selección; con la opción desactivada se aplica la búsqueda habitual.
- La vuelta a GlitchTip verificó los nuevos issues escritos por GoodSentry con los DSN anunciados originalmente. Se conservaron las páginas adelante y atrás en un orden de fechas con claves distintas.
- Una PostgreSQL, una URL, los mismos DSN locales y un servicio escritor a la vez. El ejercicio no requirió copiar datos entre servicios.
- Imagen candidata local `sha256:64ea897e062d3fc73fb951bdfe5316c9e00f94c3a746c77b1756d53006a7a25d`. Pruebas Go, análisis estático y smoke del portal nativo ejecutados en el mismo checkout. El replay público incluye selección, controles, cursores y precedencia de acceso directo en ambas aplicaciones.
