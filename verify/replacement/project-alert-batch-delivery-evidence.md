# Entrega automática de una notificación a dos webhooks

**Referencia.** La [regla de frecuencia](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/tasks.py) pertenece al proyecto. El 13 de diciembre de 2026 UTC se guardaron dos destinos genéricos en la misma regla en GlitchTip 7.0.0 para Linux amd64, imagen `sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`. Se usaron PostgreSQL 18.7 y [Sentry Go 0.50.0](../reference/fixture). Cada prueba conservó la base, URL y DSN con un solo escritor por vez.

**Control.** La referencia creó una notificación y el receptor local registró dos POST. En `30d33fd9` el candidato recibió los eventos nuevos y transcurrieron dos ciclos sin que apareciera otra notificación en el historial.

**Resultados.** En el [ensayo automático](project-alert-automatic.sh) con la corrección, la notificación 1 procedió de la referencia, la 2 del arranque ordinario y la 3 del candidato con transporte de prueba. El proceso ordinario rechazó los destinos privados. El [receptor aislado](project-alert-automatic-receipts.py) comprobó el título y el enlace del issue por destino. El destino que respondió HTTP 503 recibió `Primary_tag=alpha` y el que respondió HTTP 204 recibió `Secondary_tag=beta`. Ninguno recibió la etiqueta adicional del otro. La marca de envío acredita el intento, incluso con 503.

En la prueba de dos eventos el primer evento válido junto con otro ambiente no bastó. La siguiente ocurrencia válida activó la regla. Al volver, la referencia leyó los eventos del candidato. Se conservaron las identidades de los avisos sin recibos duplicados en los 65 segundos de observación. Se repitió el caso de un solo receptor que responde HTTP 503.

| Umbral | Webhooks | Evento del candidato leído al volver | Imagen local ordinaria |
| --- | --- | --- | --- |
| 1 | 2 | `e701b073133d4c8fbbff71385fe46bc0` | `sha256:62e59049e4c277669b202564b5f4bf5aff5ce89ad176002ef1c41e229eb9cebe` |
| 2 | 2 | `0d93b523eed74258bdd01e6dbeab3a38` | `sha256:9f9d54a80b03bd6ea1b17f85d2330e3a888098c15aa13a8103465f595a6a94cb` |
| 1 | 1 | `8409db0c9a5c48909f0a7625e1410b23` | `sha256:2d299ed9dacfa415aa2b6d9d9c3aba3adf9a0858295e3d487942f3a9e3faeabe` |

```sh
GOODSENTRY_AUTOMATIC_ALERT_BATCH=enabled bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
GOODSENTRY_AUTOMATIC_ALERT_BATCH=enabled GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD=2 bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
GOODSENTRY_AUTOMATIC_ALERT_RESPONSE=503 bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
```

El worker procesa reglas cuyos destinatarios son todos webhooks genéricos. Quedan pendientes las combinaciones con correo o chat. El ensayo no acredita entrega única si el proceso se interrumpe entre solicitudes.
