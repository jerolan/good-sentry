# Incluir el issue más reciente al probar un webhook

**Documentado.** La [API de alertas fijada](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/api.py)
permite probar un destinatario guardado. El
[contrato de la notificación](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/webhooks.py)
construye el adjunto de un issue del proyecto e incluye su enlace
y las etiquetas del destinatario.

**Referencia observada.** El receptor identificó el issue de mayor ID del proyecto.
La prueba lo distinguió de un issue anterior del mismo proyecto y de otro de ID aún
mayor en otro proyecto. GlitchTip v7.0.0 envió el título, el enlace
original, el color del error y los campos Project, Environment, Server
Name, Release y la etiqueta solicitada. Omitió la etiqueta no solicitada
y el campo de contexto cuando el issue carecía de él. La revisión
anterior, `a666dfcb`, devolvió 422 para este POST válido.

**Candidato verificado.** La imagen `sha256:c6f99711d3d473cc1234e0b3a54169483279789f95b0c583dbd4a4cf011807a7` pasó el
[ensayo con receptor local](project-alert-webhook-test.sh). El transporte
normal rechazó el destino privado y el binario de pruebas, limitado a
ese receptor, verificó la captura. GoodSentry envió el issue recién
escrito por el SDK. Al volver, GlitchTip leyó y envió el mismo issue con
la misma URL y DSN. Se comprobaron el token de solo lectura, otra
organización, un ID de regla fuera del proyecto y la prueba anterior de
proyecto vacío con respuestas HTTP 204 y 503.

- Ocurrencia inicial de GlitchTip `00d7450c461d4dbd86901b384e40085e` e issue `2`.
- Ocurrencia escrita en GoodSentry `8aaee1d7589f425586981d0e4d545a30` e issue `4`.
- Receptor local verificado en referencia, candidato y regreso con un
  escritor por vez sobre la misma PostgreSQL 18.7. También pasó el
  [reemplazo completo](replacement.sh) con la imagen
  `sha256:a58d64e0fe8076d7ee6d561afd1a4e7ab1671a36f6ecc3ab4c1752c102c30a61`.

La prueba del 12 de diciembre de 2026 usó Sentry Go 0.50.0 y el
[artefacto de referencia fijado](../reference/README.md). Cada
etiqueta solicitada tenía un solo valor. Los issues marcados para
eliminación, el envío automático y los demás tipos de destinatario
siguen pendientes en [#24](https://github.com/jerolan/good-sentry/issues/24).
