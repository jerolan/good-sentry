# Límites de fechas en las estadísticas horarias REST de logs

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). La base GoodSentry `832b29cb499b6b4de4c58a5609613eb53e0a40b0` devolvió HTTP 422 para un inicio RFC 3339 válido mientras continuaba leyendo estadísticas con los filtros anteriores.
- La prueba enfocada cubrió hora inicial inclusiva, fin exclusivo, un desplazamiento de un milisegundo, límites individuales con su complemento predeterminado, zona con desplazamiento, ventana invertida y una ventana relativa con `now`. También cruzó los límites con proyecto, nivel, servicio y entorno.
- Con registros recientes, un fin futuro de exactamente 90 días conservó la hora en el borde de la ventana limitada. Desplazar ese fin un milisegundo excluyó la misma hora. La prueba usó el campo horario almacenado y no requirió registros históricos ni futuros.
- GoodSentry `sha256:6091b40b8ac3015eba371c75e65360a2f463026de218d4835d904508c97e171a` agregó un aviso con el DSN original. GlitchTip devolvió las mismas series temporales y conteos al volver a la misma PostgreSQL y URL. Pasaron Go, análisis estático y smoke nativo.
- La evidencia de fechas cubre RFC 3339 y las formas relativas probadas.
