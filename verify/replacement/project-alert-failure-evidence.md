# Conservar el error ante un HTTP 503 del webhook automático

**Documentado.** El [registro de notificaciones](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/models.py)
marca la finalización de un intento. Para observar el resultado se comprueban
por separado la petición al [receptor local](../fixtures/project_alert_webhook_receiver.py)
y el error que devuelve la API del proyecto.

**Referencia observada.** En GlitchTip v7.0.0 para Linux amd64
(`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`),
el receptor recibió un POST para el issue `2` y respondió HTTP 503.
Después, la API autenticada devolvió el evento SDK `65cff86a40324231be6787f8203947d7` con el mismo
issue y título. El intento quedó registrado como notificación `1`.

**Candidato verificado.** El arranque normal de GoodSentry en
`a1c46f33faef3aacc8fb7733652bb6113c6c4a21`, imagen `sha256:7630ce85016f7c0b7df3a6f76d359e0c8413f5b5e5caf177d38315cae24834bf`,
mantuvo bloqueado el destino privado. Para observar el POST se ejecutó el
mismo worker con un transporte de pruebas limitado al receptor local.
El receptor respondió HTTP 503 al aviso del issue `5` y la API
conservó el evento `cfdd885a815644f8a28facacc7c73d71` asociado a ese issue, con el mismo título.
La notificación `3` quedó registrada. En los dos POST se
comprobaron el título, el ambiente y el enlace al issue original.

Al volver a la referencia se leyeron ambos eventos y se conservaron las
identidades de los avisos sin otro POST durante 65 segundos. Se alternó
un escritor por vez en la misma PostgreSQL 18.7, con la misma URL y DSN.
Esta comprobación cubre una respuesta HTTP de error. La interrupción de
la conexión o del proceso durante el envío queda pendiente.

## Reproducción local

El 13 de diciembre de 2026 UTC se ejecutó el [ensayo automático](project-alert-automatic.sh)
en el proyecto `automatic-generic-webhook` con Sentry Go 0.50.0 y el
[cliente SDK](../reference/fixture) del árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`.
La prueba volvió a consultar `/api/0/projects/{org}/{project}/events/{eventID}/`
y `/api/0/issues/{id}/` después de cada intento.

```sh
GOODSENTRY_AUTOMATIC_ALERT_RESPONSE=503 bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
bash verify/replacement/project-alert-webhook-test.sh 10.147.109.0/24
GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD=2 bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
```

El envío manual conservó los resultados HTTP 204 y 503. La regla de dos
eventos volvió a generar un único POST para el nuevo issue con HTTP 204.
