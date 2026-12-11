# Creación REST de reglas con correo estándar

**Documentado.** [GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/alerts/api.py)
expone `POST /api/0/projects/{organization_id_or_slug}/{project_slug}/alerts/`.
Devuelve 201 al guardar una regla para el proyecto. El flujo usa los permisos
`project:write` y `project:admin`, sujetos al rol de la organización.

**Referencia observada.** El 11 de diciembre de 2026, la imagen fijada
`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`
creó una regla con destinatario de correo y otra con los valores
predeterminados. Limpió espacios, elementos vacíos y duplicados de los
entornos. El token de solo lectura y la sesión de un miembro sin permiso
de escritura recibieron 403. Un proyecto ausente o una cuenta ajena
recibieron 404. Una lista de 101 entornos recibió 422. GoodSentry
`3220dd5e` podía listar las dos reglas y devolvía 401 a la creación con
un token de escritura válido.

**Candidato verificado.** El manifiesto local `sha256:739a5baadf6d0a876b25ce06d702e1ed803b90fa9718e5b0b749215cffee7c1c`
pasó `go test ./...`, `go vet ./...` y la
[prueba de reemplazo](alert-rule-create.py). GoodSentry leyó las reglas de
GlitchTip y creó tres reglas con una sesión y tokens de escritura y
administración. El alta guarda la regla y el destinatario juntos y usa
la proyección del catálogo para responder. La prueba repitió los rechazos,
comprobó que la otra organización siguió sin reglas y leyó en GlitchTip
todos los documentos creados por GoodSentry, con sus IDs.

Se alternó un escritor a la vez en la misma PostgreSQL 18.7, con la misma
URL y el mismo DSN, sin copiar datos ni disparar avisos. Se verificó el
alta sin destinatarios y con el destinatario de correo estándar con URL
vacía. La edición, los demás destinos y la entrega quedan pendientes.
