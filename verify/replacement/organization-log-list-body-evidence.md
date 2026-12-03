# Búsqueda literal en el cuerpo de los logs

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). GoodSentry `9adf4820dc101e06e363e9303290d2a0d3a47a5e` devolvió HTTP 422 para una búsqueda literal normal y conservó la lista sin filtro.
- Se verificaron subcadenas sin distinguir mayúsculas en los textos de prueba, espacios, caracteres de patrón tratados como texto, valores vacíos y repetidos, selección por proyecto y nivel, controles de acceso y páginas.
- GoodSentry `sha256:19118f9b53b00e9b468647965af2d5372820957c84b26509fcdba5cae4fe33ac` continuó un cursor de GlitchTip, leyó registros anteriores y escribió nuevos por el DSN original. GlitchTip continuó el cursor de GoodSentry y recobró la misma selección en la misma PostgreSQL y URL. Go, análisis estático y smoke nativo aprobados.
