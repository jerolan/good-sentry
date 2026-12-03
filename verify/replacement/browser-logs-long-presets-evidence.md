# Intervalos de 7, 14 y 30 días en el navegador de logs

- En [GlitchTip v7.0.0](../../docs/feature-map.md), Chromium mostró registros distintos para 7, 14 y 30 días. El registro de cuatro días permaneció en PostgreSQL. GlitchTip archivó los registros de diez y veintiún días. GoodSentry 41717bca095f921ea744cec6a9f6fe56ead7f9a6 abrió el enlace de 30 días y carecía de las opciones en el control.
- GoodSentry sha256:0e9f088a5fb9e37cf32557b876f61742c392b33e04a7698456b2d5463e8028d6 conservó proyecto, nivel, servicio y búsqueda, restauró 30 días al recargar y volvió a la ventana predeterminada de siete días con «All times». El reemplazo comprobó los registros anteriores y uno nuevo con la misma PostgreSQL, volumen de archivo, URL y DSN.
- Chromium y el smoke nativo usaron una imagen compacta local y PostgreSQL temporal en memoria. La CI usa el Dockerfile estándar.
