# Edición REST de reglas con correo estándar

**Documentado.** [GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/alerts/api.py)
expone `PUT /api/0/projects/{organization_id_or_slug}/{project_slug}/alerts/{alert_id}/`
para editar una regla en su proyecto. El permiso de escritura efectivo depende
del scope del token y del rol de la organización.

**Referencia observada.** La imagen fijada
`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`
conservó los campos omitidos y el ID de un correo existente. Omitir sus
etiquetas las conservó, mientras que enviarlas en null dejó el valor en
null. Omitir la lista de destinatarios retiró el correo de la regla. El
miembro sin autorización recibió 403. GoodSentry `561d81b8` devolvió 401
al PUT con el token de escritura que autorizaba la referencia.

**Candidato verificado.** El manifiesto local `sha256:e0213dbd6ebc2e260dd67e735781d8d147b9f49db0ac0f684a5db70a971a3d31` pasó
`go test ./...`, `go vet ./...` y el
[ensayo de reemplazo](alert-rule-edit.py). GoodSentry abrió los documentos
de GlitchTip, editó una regla por ID de organización y otra por slug, y
conservó los campos omitidos. Conservó el ID al editar el correo, lo
retiró al enviar una lista vacía y le asignó un nuevo ID al añadirlo de
nuevo. La regla con webhook quedó intacta y una cuenta ajena no pudo editar
la regla. GlitchTip volvió a leer los mismos documentos e IDs sobre la
misma PostgreSQL, URL y DSN. Se alternó un escritor cada vez y no se
dispararon avisos.

El alcance cubre las reglas con correo estándar de URL vacía o sin
destinatarios. La edición de otros destinos queda pendiente.
