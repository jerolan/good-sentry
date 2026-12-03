# Filtro de nivel para el listado REST de registros de log

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). GoodSentry `789af586c86d15ed0b14b64082b36cb13149a1b0` devolvió HTTP 422 para una selección ordinaria de nivel mientras seguía mostrando la lista sin ese filtro.
- La selección repetida reconoce nombres sin distinguir mayúsculas y el alias `warning`. Los nombres desconocidos se ignoran. Se verificaron niveles sin coincidencias, intersección con los proyectos, conteos y enlaces hacia adelante que conservan la selección.
- GoodSentry `sha256:3883cfdf6ce2ffae48a5cd9f8e1ab15d938568a1d03b450263d549d207c34357` continuó un cursor de GlitchTip, leyó registros anteriores y capturó nuevos por el DSN existente. Al volver, GlitchTip continuó el cursor de GoodSentry y devolvió los mismos registros filtrados en la misma PostgreSQL y URL. Go, análisis estático y smoke nativo aprobados.
