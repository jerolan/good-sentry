# Catálogo REST de reglas de alerta por proyecto

**Documentado.** [GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/alerts/api.py)
expone `GET /api/0/projects/{organization_id_or_slug}/{project_slug}/alerts/`.
La lista devuelve el nombre, los umbrales, los entornos, el modo de
disponibilidad y los destinatarios de cada regla. Se pagina por fecha de
creación.

**Referencia observada.** El 11 de diciembre de 2026, la imagen fijada
`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`
devolvió primero la regla más reciente. Con una regla por página, ambas
páginas informaron `X-Hits: 2` y `X-Max-Hits: 1000`. La sesión y el token
`project:read` leyeron el mismo catálogo por slug o ID de organización. Un
token `event:read` recibió 403. Los proyectos u organizaciones ausentes y los
proyectos fuera del ámbito devolvieron una lista vacía. En GoodSentry
`d9888659`, el mismo token funcionaba en el detalle de proyecto y recibía
401 al consultar su catálogo de alertas.

**Candidato verificado.** El manifiesto local
`sha256:8c83ce0871df4aeb5563d9e41d5ded17d6f660b10ae828af25c28b8c5e1656d3` pasó la [prueba de catálogo](alert-rule-catalog.py),
`go test ./...` y `go vet ./...`. GoodSentry continuó los cursores de
GlitchTip y GlitchTip continuó el de GoodSentry. Los documentos coincidieron,
incluidos los entornos, los valores nulos y los campos de un destinatario
de correo. El ensayo alternó un escritor a la vez sobre el mismo
contenedor PostgreSQL 18.7 y la misma URL. La prueba de catálogo no usa
ingesta SDK ni dispara notificaciones. La suite de reemplazo que la incorpora
conserva también el DSN de su flujo de errores.

La edición, el disparo, la entrega, otros tipos de destinatario y los
empates de fecha quedan pendientes de verificación.
