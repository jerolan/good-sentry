# Lista de alertas de proyecto en el navegador

**Documentado.** La [interfaz fijada](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/projects/project-detail/project-alerts/project-alerts.component.html)
carga la pestaña Alerts del proyecto. La lista incluye las condiciones, los
entornos y la información de destinatarios. Los miembros pueden leer las
reglas de su proyecto.

**Referencia observada.** La imagen
`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`
abrió Alerts por teclado en Chromium con una cuenta propietaria y otra
miembro. Ambas vieron los mismos umbrales, disponibilidad, entorno y
destinatario de correo de equipo. Otro proyecto mostró el estado vacío.
El navegador de otra organización, con el mismo slug de proyecto, vio
solo su propia regla. Con 201 reglas, la pantalla mostró las 100 más
recientes. GoodSentry `ef0c70d8` carecía de ese enlace y devolvía 404 al
abrir la ruta propuesta.

**Candidato verificado.** El manifiesto local `sha256:b9d80663aba9cef4022b2af0e999a58098ba0b8e5628b82d7305f7c0e10ec18b`
pasó el [ensayo de Chromium](project-alerts-browser.sh) junto con
`go test ./...` y `go vet ./...`. El enlace Alerts de GoodSentry abrió
una tabla accesible con nombres, condiciones, entornos y tipos de
destinatario. La pantalla conserva la ventana de las 100 reglas más
recientes. Un miembro de otra organización recibió 404 al abrir el ID de
proyecto ajeno. El operador local autenticado también leyó el proyecto.
Las dos aplicaciones mostraron sus datos durante el ensayo
con una sola PostgreSQL 18.7, la misma URL pública y el mismo DSN, con un
escritor a la vez. El ensayo no envió avisos.

La vista muestra el tipo de destinatario y los equipos de correo. La
edición y la entrega en el navegador quedan pendientes. El ensayo usa
Chromium y Playwright y recibe sus rutas mediante
`GOODSENTRY_TEST_CHROMIUM` y `PLAYWRIGHT_CORE_PATH`.

La corrida usó Chromium 156.0.8078.4 y Playwright Core 1.56.1.
