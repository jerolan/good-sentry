# Combinar filtros de etiquetas de issues

**Contrato documentado.** El listado admite [presencia de una clave](project-issue-tag-presence-evidence.md) y [valor exacto](project-issue-tag-value-evidence.md). Se contrastaron las combinaciones en las rutas de [proyecto y organización](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py).

**Referencia observada.** El 13 de diciembre de 2026 UTC, GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) encontró `0d875dce188c415b8a2045f64540b0a9` con `color:blue region:north`. Repetir un valor mantuvo el resultado y una condición ausente dejó la lista vacía. GoodSentry en `0e374aa0` rechazó la combinación con HTTP 422.

**Candidato verificado.** La imagen `sha256:4f382a77d71924cdd39b5baf6851db98c67dbaf1b7a0c9c326d1927283edc062` creó un segundo issue con `f6ce6bfd80974c3aa19278a719e8a867` y añadió `c2633c823b1e4014918c919d39623513` al primero. Las etiquetas se combinaron entre ocurrencias del mismo issue. Los siguientes resultados se conservaron al volver a la referencia y repetir la primera captura con `aef34534149646c4a8d3e02e08fbccf6`.

| Consulta | Resultado |
| --- | --- |
| `color:green color:blue` | Solo el primer issue, con dos ocurrencias y luego tres |
| `region:west color:blue` | El mismo resultado, con cada etiqueta en una ocurrencia distinta |
| `color:red team:"fixture team"` | Solo el segundo issue |
| `color:blue color:red` | Vacío, los valores pertenecen a issues distintos |
| `has:color has:region` | Ambos issues, una fila por issue |
| `has:missing has:color` | Vacío |

El [ensayo](organization-issue-link-browser.sh) comparó [18 consultas por ruta y fase](organization-issue-link-browser.py) por ID y recuento. Se usaron notification-link-project, Sentry Go 0.50.0 (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`), la misma PostgreSQL 18.7, URL y DSN, con un escritor por vez. Chromium 156 y Playwright Core 1.56.1 también verificaron las gráficas y los enlaces de los issues. Quedan fuera las claves de estado repetidas y el filtrado de acciones masivas.

También pasó el [reemplazo completo](replacement.sh). La huella de esquema e historial de migraciones `a10f6c14138684ef61e1d0bfcda721e92e9465ca98d7469516502791f50c1a17` permaneció igual y no hubo DDL adicional durante el corte local.
