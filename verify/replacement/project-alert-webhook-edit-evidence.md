# Editar un receptor webhook genérico mediante REST

**Documentado.** La [API de alertas fijada](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/api.py)
actualiza los destinatarios según el tipo y la URL. Aquí se comprueba
una regla existente con un solo receptor genérico suministrado de
forma explícita al editar.

**Referencia observada.** GlitchTip v7.0.0 conservó el ID y los tags
originales ante una URL equivalente con el puerto predeterminado.
Cambiar la URL creó un receptor con otro ID y conservó el ID de la
regla. Repetir la solicitud conservó el ID nuevo. GoodSentry
`85ee2e4e` devolvió 422 para el mismo tipo de edición autorizada.

**Candidato verificado.** La imagen `sha256:c7d71622b755164dcda7b0253e1fb7f27b3b0b9bbebfd76d97920f6feccb78b2` pasó el
[reemplazo bidireccional](replacement.sh) sobre PostgreSQL 18.7.
Ambos servicios editaron una regla. El ensayo conservó campos ajenos
al cambio, verificó tags omitidos, explícitos y nulos, e incluyó el
rechazo de un miembro, un token de lectura y un token de otra
organización. Solo se sustituyó el receptor cuya URL cambió. El
regreso leyó los dos resultados y mantuvo el DSN original. También
pasaron la edición por REST y Chromium de correo estándar y el
borrado de alertas.

El ensayo usó URLs de dominio reservado y alternó un escritor en
la misma PostgreSQL y URL. La conversión de tipos, varios
destinatarios y la entrega siguen pendientes en [#24](https://github.com/jerolan/good-sentry/issues/24).
