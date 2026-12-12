# Confirmación de borrado de alertas en el navegador

**Documentado.** El [editor fijado](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/projects/project-detail/project-alerts/alert-edit/alert-edit.component.html)
muestra Delete alert a las cuentas que pueden administrar el proyecto. La
confirmación identifica la regla guardada antes de enviar el borrado.

**Referencia observada.** Chromium abrió la confirmación por teclado,
enfocó Cancel y conservó el texto sin guardar al cerrar. Cancelar no envió
DELETE. Una confirmación devolvió 204 y abrió la lista, donde seguía la
regla vecina. GoodSentry `8f4fe065` ya permitía editar la regla y no
ofrecía confirmación de borrado en el editor.

**Candidato verificado.** El manifiesto local `sha256:05d797a6a72fed7fdc4eaed3e60387bf390a4529e5be43500fed5ecaddb34715` pasó
[la prueba de confirmación](project-alert-delete-browser.sh), la
[regresión de edición](project-alert-edit-browser.sh), `go test ./...`
y `go vet ./...`. En una regla sin nombre, la confirmación mostró
`Uptime alert`. Cancel mantuvo el borrador y no envió el formulario.
Confirmar una vez volvió a la lista y retiró solo la regla seleccionada.
La cuenta miembro recibió 403 y la de otra organización recibió 404.
GlitchTip volvió a mostrar la regla vecina y leyó el estado tras ambos
borrados. También siguieron legibles el issue y el evento original del
SDK. Hubo un escritor por vez y se conservó la PostgreSQL 18.7, la URL
pública y el DSN. El ensayo no disparó avisos.

La confirmación reutiliza la eliminación transaccional de REST. El
listado y el formulario admiten el alcance ya verificado del editor.

La corrida usó Chromium 156.0.8078.4, Playwright Core 1.56.1 y Sentry Go 0.50.0.
