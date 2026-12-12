# Probar un webhook guardado desde un proyecto nuevo

**Documentado.** La [API de alertas fijada](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/api.py)
ofrece un POST de prueba sobre un destinatario guardado. El
[esquema de resultado](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/schema.py)
proyecta el tipo, estado y mensaje por destinatario.

**Referencia observada.** En un proyecto sin issues, GlitchTip v7.0.0
hizo un POST por webhook genérico autorizado y omitió el email con
estado `skipped`. El receptor local contestó HTTP 204 y HTTP 503 en
ensayos separados. La API devolvió `sent` en ambos. La solicitud con
token ajeno recibió 404 y el token de lectura recibió 403. Un
selector de otra regla devolvió la lista vacía. La revisión anterior
de GoodSentry, `f81cbf37`, devolvió 401 a la prueba válida.

**Candidato verificado.** La imagen `sha256:0fe6549a3d76a8c4193929ecd6c56aded8ee6447339e0fd48e84fd5d3625c084` pasó el
[ensayo con receptor local](project-alert-webhook-test.sh).
El transporte normal rechazó el destino privado. La fixture inyectó
un transporte aislado y registró un solo POST por prueba, con
`text` y un adjunto que contiene `title`, `title_link` y `text`.
GoodSentry usó su propia marca en el mensaje. El receptor volvió a
contestar 204 y 503 y la API informó `sent` para las dos respuestas.
El resultado de la API identifica la solicitud enviada, y la
evidencia del receptor identifica el código de respuesta efectivo.
Regresó GlitchTip y leyó las mismas reglas y el DSN original. Pasó
también el [reemplazo completo](replacement.sh).

Los ensayos se ejecutaron fuera de producción y conservaron
una PostgreSQL 18.7, URL y DSN con un escritor por vez. El formato
con issues existentes se verificó [por separado](project-alert-webhook-issue-test-evidence.md). Otros destinos, equivalencia ante errores de
conexión y avisos automáticos siguen pendientes en [#24](https://github.com/jerolan/good-sentry/issues/24).
