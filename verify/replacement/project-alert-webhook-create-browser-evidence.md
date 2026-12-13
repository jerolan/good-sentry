# Crear una regla con webhook genérico desde Alerts

**Documentado.** El [formulario fijado de destinatarios](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/projects/project-detail/project-alerts/new-recipient/new-recipient.component.html)
permite elegir un webhook genérico e introducir su URL. La
[API de alertas fijada](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/api.py)
devuelve la regla y los destinatarios guardados.

**Referencia observada.** El propietario canceló una regla con una
URL en borrador y Chromium verificó que una dirección sin esquema
no podía agregarse. Tras guardar una dirección HTTPS, la API mostró
una regla con dos eventos en diez minutos y un solo destinatario.
Un miembro de lectura vio las reglas sin poder crear otra. La
revisión anterior de GoodSentry, `57cc55ca`, solo presentó la
opción de correo en el formulario de alta.

**Candidato verificado.** La imagen `sha256:87b71014066477f25b3f482580ca78050a86b1e411a2cebcc9430d97c538485a` pasó la
[prueba en Chromium](project-alert-webhook-create-browser.sh).
Se comprobó la cancelación, la retroalimentación para una URL de
esquema no admitido y el alta protegida por el rol. Tras guardar,
el propietario pudo abrir la prueba del destinatario desde Alerts.
La API conservó el ID, URL y condiciones de ambas reglas nuevas
y la regla de correo original. La referencia volvió a abrir la
regla creada por GoodSentry. El ensayo se limitó a guardar la URL
de un destino reservado para pruebas.

La corrida del 12 de diciembre de 2026 conservó PostgreSQL 18.7,
la URL y el DSN con un escritor por vez. También pasó el
[reemplazo completo](replacement.sh), con la imagen `sha256:4dee930c988a274142c16c2216113495c863e7e9e41302d1a8995da51739726e`.

La edición de webhooks y los tags o varios destinatarios en el
formulario siguen en [#24](https://github.com/jerolan/good-sentry/issues/24).
