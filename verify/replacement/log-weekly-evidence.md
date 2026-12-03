# Rangos UTC semanales para estadísticas horarias de logs

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). En una base desechable se desacopló un rango semanal vacío con GlitchTip detenido. La base GoodSentry `b4bf078f1e42b30b73782ada79d22d903a810523` devolvió HTTP 500 para un envelope ordinario sin ese rango y no persistió ningún registro del lote.
- El arranque de GoodSentry agregó el rango semanal con sus subparticiones hash y conservó los rangos hermanos. En el segundo arranque se observaron el mismo catálogo y los mismos registros. La candidata capturó el lote por el DSN original y, al volver, GlitchTip leyó el detalle, las cuentas horarias y los recursos.
- Se mantuvieron la base PostgreSQL, la URL y el DSN originales. El replay integral comprueba el rango semanal anterior y el flujo diario existente. Candidata local `sha256:46c879bfb41deae8b9f9aee7220d4a6063f13ec447242d73a70760bf63d2849c`, pruebas Go, análisis estático, smoke nativo y reemplazo completo aprobados antes de publicar.
- La conciliación periódica agrega rangos acotados. La retención y el archivo siguen pendientes.
