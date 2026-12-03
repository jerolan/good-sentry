# Captura por envelope SDK dedicado a logs estructurados

- Referencia autohospedada GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). La referencia capturó dos logs con un envelope SDK ordinario. La base GoodSentry `46e93abd7ca2f8489223ec02deb72349a09058b9` devolvió HTTP 204 para ese tipo de envelope y mantuvo solo los registros originales.
- Sobre las particiones existentes de GlitchTip, la candidata autenticó el DSN original, capturó los mensajes con severidad, atributos, fecha del cliente y referencias de traza y span, y expuso los originales y los nuevos por REST. Un segundo proyecto no recibió los registros.
- Al regresar, GlitchTip devolvió los mismos detalles de las dos generaciones, los conteos por hora en UTC y las entradas de servicio, entorno y host. Los registros, conteos y recursos nuevos se escribieron en una sola operación PostgreSQL. La prueba usó una sola base, URL y DSN, con un escritor a la vez.
- La política de depuración configurada en el proyecto prevaleció sobre la predeterminada de la instancia. Un proyecto de prueba aplicó su marcador de redacción al cuerpo y a atributos sensibles, conservó los atributos de control y dio el mismo resultado al volver a GlitchTip.
- Imagen candidata local `sha256:aaaf3f71650ec1d7cc2552c5a08ac523adfbb1bfb138db2c3331bfbe1ae45cfa`. Pasaron las pruebas Go, el análisis estático, el smoke nativo y el reemplazo integral antes de publicar en main.
- Los envelopes mixtos, los transportes OTel y OTLP, la lectura propia de estadísticas y recursos y el ciclo de las particiones siguen pendientes.
