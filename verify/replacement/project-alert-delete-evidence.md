# Eliminación REST de una regla de alerta

**Documentado.** [GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/alerts/api.py)
expone `DELETE /api/0/projects/{organization_id_or_slug}/{project_slug}/alerts/{alert_id}/`.
Exige `project:admin`, está limitado al proyecto y devuelve 204 al
eliminar la regla.

**Referencia observada.** En la imagen fijada
`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`,
el administrador obtuvo 204 y al repetir obtuvo 404. El miembro y los
tokens de lectura y escritura recibieron 403. La organización ajena y
el proyecto vecino recibieron 404. PostgreSQL confirmó que los vínculos
entre reglas, destinatarios y notificaciones tienen claves foráneas
`NO ACTION`. GlitchTip eliminó las dependencias de la regla al borrar.
El GoodSentry `906aac6a` devolvió 401 con un token válido para la ruta
de eliminación y la regla siguió visible.

**Candidato verificado.** El manifiesto local `sha256:773365ed533fffe69c4b158d05689419350c95697d1f6bfc37b92374acadcb23` pasó
`go test ./...`, `go vet ./...` y el
[ensayo REST](project-alert-delete.py). GoodSentry eliminó una regla con
el token de administración por ID de organización y otra con una sesión
propietaria por slug. Una transacción retiró los destinatarios, las
notificaciones y los vínculos de esas reglas. El historial de la regla
vecina y los datos de otros proyectos siguieron iguales. Un evento del
SDK Go y su issue permanecieron legibles. GlitchTip volvió a leer ese
estado sobre la misma PostgreSQL 18.7, con la misma URL y el mismo DSN.
Se alternó un escritor por vez. El historial de notificaciones de la
fixture estaba marcado como enviado y la prueba no disparó avisos.

La confirmación de borrado en el navegador queda pendiente.
