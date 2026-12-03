# Intervalos recientes en el navegador de logs

- En [GlitchTip v7.0.0](../../docs/feature-map.md), Chromium seleccionó última hora, últimas 24 horas y todo el intervalo disponible. Un registro de dos horas de antigüedad se ocultó para la última hora y reapareció al ampliar el intervalo. GoodSentry 87ecbdf8b644ac0a1281b6488362d1d414b70f0f mostraba los registros y carecía del selector.
- GoodSentry sha256:f9c84ce4a781ec311bc70bdbdcb5279c2b2cea7da36e175e56c69d8f571a90c4 verificó los mismos intervalos, recarga y combinación con proyecto, servicio, nivel y búsqueda. Se verificaron registros anteriores y nuevos al alternar con la misma PostgreSQL, URL y DSN.
- Chromium y smoke nativo usaron la imagen compacta local. La CI usó el Dockerfile estándar. Quedan pendientes los intervalos personalizados y los demás valores del selector de GlitchTip.
