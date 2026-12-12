# Edición de alertas con correo estándar en el navegador

**Documentado.** El [editor fijado](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/projects/project-detail/project-alerts/alert-edit/alert-edit.component.html)
abre una regla desde su nombre en Alerts. El formulario carga las
condiciones, los entornos y el destinatario existentes antes de guardar.

**Referencia observada.** En GlitchTip v7.0.0, Chromium abrió el editor por
teclado y conservó un entorno ya ausente del catálogo. Una regla histórica
con conteo cero y una ventana de cinco minutos cargó un evento y cinco
minutos. Cancelar devolvió a la lista. Al guardar cambios en otra regla,
GlitchTip conservó el ID y las etiquetas del destinatario de correo.
GoodSentry `8c50e431` abría la lista de reglas y devolvía 404 en la ruta
de edición.

**Candidato verificado.** El manifiesto local `sha256:3eeade97fcaf144baaaa75032c96fed46c5772a2955ed45d4a477f35b31aa6e0`
pasó [la prueba de edición en Chromium](project-alert-edit-browser.sh),
la [regresión de alta](project-alert-create-browser.sh), `go test ./...`
y `go vet ./...`. GoodSentry conservó los valores precargados y las
etiquetas del destinatario, guardó sobre el mismo ID y permitió añadir
correo estándar a otra regla. La regla con webhook quedó intacta y el
miembro sin permiso recibió 403 al abrir el editor. GlitchTip volvió a
leer ambos documentos editados. Hubo un escritor a la vez y se conservó
la instancia PostgreSQL 18.7, la URL pública y el DSN del SDK.

El formulario cubre el correo estándar y las reglas sin destinatario. El
ensayo no disparó notificaciones.

La corrida usó Chromium 156.0.8078.4, Playwright Core 1.56.1 y Sentry Go 0.50.0.
