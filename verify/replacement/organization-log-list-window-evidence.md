# Ventana de tiempo explícita en el listado REST de logs

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). GoodSentry c75f05879f9f7298ac58bca299e75701cb4c8f98 devolvió HTTP 422 para una ventana ordinaria y conservó la lista sin filtro.
- Se verificaron el inicio incluido, el fin excluido, la resolución de un milisegundo, las zonas equivalentes, los límites independientes, las expresiones relativas probadas y los parámetros repetidos.
- GoodSentry sha256:1fba37c8d52233dd4052e22928b9f40dd3cc28c7759e10a8423a9717802e72a9 y GlitchTip devolvieron registros anteriores y nuevos, conservaron el ámbito de acceso y continuaron los cursores con la misma PostgreSQL, URL y DSN. Go, análisis estático y smoke nativo aprobados. La evidencia cubre registros recientes en PostgreSQL y las formas de fecha probadas.
