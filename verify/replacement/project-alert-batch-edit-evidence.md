# Editar reglas con webhooks y correo mediante PUT

**Contrato observado.** La [API de actualización](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/api.py) reemplaza la lista de destinatarios. Omitir `alertRecipients` vació la lista incluso en una regla con webhook. En un destino conservado, omitir `tagsToAdd` mantuvo sus etiquetas. Para conservar un destinatario al cambiar el nombre de la regla hay que incluirlo en la solicitud.

El [ensayo REST](alert-rule-edit.py) del 13 de diciembre de 2026 UTC usó GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) y PostgreSQL 18.7. La versión de GoodSentry `4b209419` respondió 422 al recibir una lista en la prueba de permiso de lectura donde la referencia devolvió 403. La imagen corregida fue `sha256:9029c5b78156384fcfd577b1f1b4f9274a3fa150e2439842726718b9c195f384`.

| Servicio | Webhook conservado | Webhook sustituido | Correo retirado en la siguiente edición |
| --- | --- | --- | --- |
| Referencia | 11 | 13 pasó a 14 | 12 |
| GoodSentry | 7 | 9 pasó a 25 | 8 |

**Verificado.** Se reordenó la lista y se normalizó la URL sin cambiar el ID del receptor conservado. Repetir el PUT devolvió los mismos objetos. La siguiente edición actualizó las etiquetas y eliminó el correo. El token de lectura y el miembro sin permisos recibieron 403. La cuenta ajena obtuvo 404. Una segunda URL inválida dio 422 sin alterar la regla. GoodSentry protegió una regla de chat que todavía no puede editar.

Al volver sobre la misma base, URL y DSN con un escritor por vez, la referencia leyó las reglas y destinatarios editados. Se usaron direcciones de ejemplo sin enviar avisos. Se repitieron las pruebas de creación REST y de formularios individuales en Chromium. La gestión de varios destinos desde el navegador sigue pendiente.
