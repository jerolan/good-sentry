# Envelopes Sentry con evento y log

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md) y [formato de envelopes de Sentry](https://develop.sentry.dev/sdk/foundations/envelopes/). GoodSentry 8c5a21d926a611076e7bc2d96e83058c98663b9b devolvió el acuse y guardó el evento, pero omitió los logs de los envelopes mixtos probados.
- Se verificaron ambos órdenes de ítems, identificación por el DSN existente, HTTP 200 con el identificador del evento, consultas de ambos registros, aislamiento y conteos. Cuando los logs estaban deshabilitados, el evento se conservó y el log no se escribió en ambos servicios.
- GoodSentry sha256:efcc8033b0be6fd6f82e7a6888ce942592de7f1ce59e92b3c6d581f78617a5f4 leyó los registros anteriores y añadió eventos y logs nuevos. GlitchTip retomó la misma PostgreSQL, URL y DSN y devolvió ambos tipos y sus agregados. Las escrituras del evento y de los logs se manejan de forma independiente.
- La prueba enfocada, el smoke nativo y el reemplazo local usaron la imagen compacta de la VM. La CI usó el Dockerfile estándar. El alcance cubre los ítems válidos de evento y log estructurado.
