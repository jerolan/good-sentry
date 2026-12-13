# Entregar automáticamente un issue nuevo a un webhook genérico

**Documentado.** La [evaluación periódica fijada](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/tasks.py)
comprueba los eventos de la ventana y el ambiente, relaciona los issues
con una notificación y solicita el envío. El
[modelo de notificación](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/models.py)
registra el fin del intento. El receptor permite comprobar una entrega
de manera independiente de ese estado.

**Referencia observada.** Una regla de un evento en diez minutos con
un webhook guardado produjo un POST al receptor durante una
evaluación natural de GlitchTip v7.0.0. El issue de otro ambiente y
un segundo evento del mismo issue ya notificado no produjeron otro
aviso. GoodSentry `2f877ede` conservó un issue nuevo del SDK sin
registrar aviso automático en el mismo plazo de observación.

**Candidato verificado.** La imagen `sha256:b6190afb047937b62dc88d1d3f864c903f65f1cde15cf0a1d7eebac847b009c3` pasó el
[ensayo de envío automático](project-alert-automatic.sh). En el arranque
normal, dos issues elegibles quedaron vinculados a una sola
notificación. El receptor privado no registró ninguno de esos envíos.
El servidor aislado de pruebas usó el mismo worker y solo el transporte
limitado al receptor. Allí un nuevo error del SDK produjo un POST
automático con su título, ambiente y enlace original.

- Referencia: ocurrencia `c71e8cb2835042c182e7f2be24d62441`, issue `2`,
  notificación `1`.
- GoodSentry: ocurrencia `44a3b6af92c742bda2d5a8c3b2d3a3e9`, issue `5`,
  notificación `3`.
- Al volver, la referencia conservó las identidades y los estados de
  intento sin repetir entregas durante la evaluación observada.

El ensayo del 13 de diciembre de 2026 UTC usó PostgreSQL 18.7 y
Sentry Go 0.50.0, con la misma base, URL y DSN y un escritor por vez.
También pasaron la [prueba del envío manual](project-alert-webhook-test.sh)
y el [reemplazo completo](replacement.sh), con la imagen
`sha256:b8b96de320340345bf223b63b5cecf19b8c40bda614727f5036d65dae4992fd7`.

Las reglas con umbrales mayores que uno, el contenido de un mensaje con
varios adjuntos, otros proveedores y la recuperación ante fallos
siguen en [#24](https://github.com/jerolan/good-sentry/issues/24).
La evidencia de recepción cubre los envíos observados. Un estado de
intento guardado no establece la entrega ni la ausencia de duplicados
ante un fallo entre HTTP y la confirmación de PostgreSQL.
