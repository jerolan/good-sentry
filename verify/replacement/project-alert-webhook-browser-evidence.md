# Probar un webhook guardado desde Alerts

**Documentado.** El [editor fijado de la referencia](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/projects/project-detail/project-alerts/alert-edit/alert-edit.component.html)
ofrece **Send test** para un destinatario guardado. El
[cliente de alertas](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/projects/project-detail/project-alerts/project-alerts.service.ts)
envía al destinatario indicado y muestra el resultado.

**Referencia observada.** Chromium abrió Alerts y la regla guardada en
GlitchTip v7.0.0. Abrir y cerrar su menú no produjo ningún envío.
Al elegir la acción, Chromium verificó un POST para el ID del
destinatario, el resultado visible y una sola captura del receptor
local. El miembro de lectura vio la regla sin la acción. La revisión
anterior de GoodSentry, `59f5ebe2`, mostró la regla como texto y
devolvió 422 desde el editor de correo.

**Candidato verificado.** La imagen `sha256:75d96d64fc52202a62d1a8816749a706cc3b256265070b34d14f559c29ed7cd6` pasó la
[prueba en Chromium](project-alert-webhook-browser.sh) el 12 de
diciembre de 2026. El propietario abrió la acción con el teclado y
volvió a Alerts sin enviar nada. Una cuenta miembro recibió 403
en la página directa y una ajena recibió 404. Se verificó el hash
del script y que su conexión permaneció en el mismo origen. En la
imagen normal, la acción mostró el rechazo del destino privado.
El binario aislado sirvió las mismas rutas con el transporte de
pruebas limitado al receptor local. De esa forma Chromium mostró
el éxito y el receptor confirmó exactamente un POST autorizado.

La prueba conservó la regla, su destinatario y la configuración de
correo de control. GlitchTip volvió a abrir la regla en la misma
PostgreSQL 18.7, URL y DSN con un escritor por vez. También pasó el
[reemplazo completo](replacement.sh), con la imagen `sha256:97db1b8965f3e8ad52149548429b076bd50f8b2ba29730bd33aebffb62cae024`.

La edición de webhooks, las reglas con varios destinatarios y el
envío automático siguen pendientes en [#24](https://github.com/jerolan/good-sentry/issues/24).
