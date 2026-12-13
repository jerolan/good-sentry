# Dos eventos del mismo issue en el ambiente elegido

**Documentado.** La [evaluación de reglas](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/tasks.py)
cuenta por issue los eventos de la ventana en los ambientes seleccionados.
La prueba usa el proyecto local `automatic-generic-webhook`, un receptor
genérico y una regla de dos eventos en diez minutos.

**Referencia observada.** GlitchTip v7.0.0
(`linux/amd64` `sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`)
no avisó durante 65 segundos con un evento válido, otro de distinto
ambiente en el mismo issue y uno válido en otro issue. Al recibir el
segundo válido en el issue `1` (`4f57eab4f28e4c77adcdbf7e65dd1174` y
`84dd9336f0b34a4b86e396e1580541e4`), entregó la notificación `1`.
Una repetición no generó otro aviso durante el ciclo observado.
GoodSentry `bc281778` había guardado dos eventos válidos de un issue nuevo
sin registrar ni entregar el aviso en 65 segundos.

**Candidato verificado.** La imagen `sha256:bb3564b136cc76e912562dd5db0afe8aedd1fd9ccf4aad078e33ad9598217f47` conservó separados
los issues y ambientes en el arranque normal. Tras el segundo evento
válido del issue `3`, guardó la notificación `2`.
La protección de destinos privados impidió contactar al receptor local.
Con el mismo worker y el transporte restringido al receptor en el binario
de pruebas, los eventos `d67395b3ffa345af96bf09313ad199da` y `57c3672d676a4765aba346dca1265417` del issue
`5` produjeron una entrega con su título, ambiente y enlace
original. El receptor no recibió nada nuevo antes del segundo evento
válido. La notificación `3` y las anteriores conservaron
sus identidades al volver a la referencia, sin reenvío durante 65 segundos.

El 13 de diciembre de 2026 UTC se ejecutó
`GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD=2 bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24`
con PostgreSQL 18.7, Sentry Go 0.50.0 y el [cliente del ensayo](../reference/fixture)
en la revisión de árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`.
El [ensayo](project-alert-automatic.sh) alternó un escritor a la vez
sobre la misma base, URL y DSN. También pasó con el umbral predeterminado
de un evento y se verificó el [reemplazo integral](replacement.sh)
con la imagen `sha256:3608b17fc0b8cc5f6212acb8480113dbb49ae56d40274b39c4cd601bf4f3bf3c`.

Quedan pendientes el vencimiento de la ventana, los fallos de entrega y
otros tipos de destinatarios. Esta prueba no acredita un corte en producción.
