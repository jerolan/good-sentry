# Catálogo REST de recursos de logs

- Referencia autohospedada GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). GoodSentry `5ad6470862f4e39a7601f563494c71b82bb73fe2` devolvió HTTP 404 para el catálogo, aunque el mismo token tenía acceso al detalle de eventos.
- Se verificaron recursos compartidos entre proyectos, separación por tipo, observaciones repetidas, orden descendente por fecha y marca de milisegundos. Se compararon grupos con la misma fecha sin requerir un orden interno. La selección desconocida quedó vacía y la selección de tipo vacía devolvió todos los tipos.
- Una organización de prueba aislada tenía 103 recursos distintos. El catálogo devolvió 100 tanto sin filtro como al seleccionar el tipo presente. Las pruebas verificaron alcance por organización, sesión y permisos de token.
- GoodSentry `sha256:dd55334110cde2cc40746ac9aeacfd7bd32dd954548d254cb940665fb108d9d9` leyó los recursos anteriores y registró nuevos recursos y una observación posterior con los DSN originales. GlitchTip devolvió los mismos nombres, tipos y fechas tras el reemplazo sobre la misma PostgreSQL y URL. Pasaron Go, análisis estático y smoke nativo.
