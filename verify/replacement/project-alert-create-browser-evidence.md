# Alta de alertas con correo estándar en el navegador

**Documentado.** El [formulario fijado](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/projects/project-detail/project-alerts/alert-edit/alert-edit.component.html)
abre New alert para quienes pueden escribir. Tiene frecuencia de eventos,
disponibilidad, selección de entornos y destinatarios.

**Referencia observada.** En GlitchTip v7.0.0
(`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`),
Chromium abrió el formulario por teclado con correo de equipo y un evento
en un minuto como valores iniciales. Mostró validación para un número
cero y para una regla sin condiciones. Cancelar descartó el borrador.
Un evento del SDK Go local hizo visible el entorno `production`. La cuenta
propietaria creó una regla de tres eventos en diez minutos limitada a
ese entorno y una regla de disponibilidad sin destinatario. La cuenta
miembro las leyó y no pudo iniciar su alta. GoodSentry `b644ef1b` tenía
la lista y devolvía 404 para la ruta de alta propuesta.

**Candidato verificado.** El manifiesto local `sha256:2f8e9cca09334fd1e23e0365547dc016b0c45f3d8447214b04d623dde8dc61d3` pasó
[la prueba de alta en Chromium](project-alert-create-browser.sh), la
[regresión de lista](project-alerts-browser.sh), `go test ./...` y
`go vet ./...`. El formulario reutiliza la escritura atómica de REST.
Conservó la selección de entorno válida y rechazó la desactualizada con
422 antes de insertar. GoodSentry leyó las reglas de GlitchTip y creó dos
reglas equivalentes. GlitchTip volvió a mostrar las nuevas reglas, con
los mismos IDs, umbrales, entornos y destinatario. Hubo un escritor a la
vez, con la misma PostgreSQL 18.7, la misma URL y el mismo DSN. El evento
de prueba precedió al alta de reglas. No se enviaron avisos.

El alcance cubre el alta por sesión de las reglas con correo estándar o
sin destinatarios. La edición web y otros tipos de destinatario siguen
pendientes.

La corrida usó Chromium 156.0.8078.4, Playwright Core 1.56.1 y Sentry Go 0.50.0.
