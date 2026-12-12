# Guardar un receptor webhook genérico mediante REST

**Documentado.** La [API fijada de alertas](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/api.py)
acepta un receptor webhook al crear una regla de proyecto. Su
[esquema público](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/schema.py)
describe la URL y los tags del receptor.

**Referencia observada.** GlitchTip v7.0.0 guardó un receptor de dominio
reservado por regla, normalizó un host con mayúsculas y retiró el
puerto predeterminado. El resultado conservó la ruta, los tags
explícitos y la lista vacía predeterminada. La revisión anterior de
GoodSentry, `13de5a1d`, devolvió 422 para la solicitud autorizada.

**Candidato verificado.** La imagen `sha256:18f02741fdd60ad19f5bcad5a0c6131a4849ae27defc314b7e7fef2840c98358` pasó el
[ensayo bidireccional](replacement.sh) sobre una PostgreSQL 18.7.
GoodSentry leyó los receptores creados por la referencia y creó reglas
con un receptor HTTP o HTTPS. GlitchTip volvió a leer los mismos
IDs de reglas y destinatarios, URLs, tags y configuración. La
prueba comprobó el rechazo del token de solo lectura, de otra
organización y de una URL inválida. También pasaron el alta y la
edición de reglas de correo estándar mediante REST y Chromium.

Los ensayos conservan la URL y el DSN SDK y alternan un escritor.
La configuración se comprobó con destinos reservados. El envío,
la edición de webhooks, otros tipos y combinaciones de varios
receptores siguen pendientes en [#24](https://github.com/jerolan/good-sentry/issues/24).
