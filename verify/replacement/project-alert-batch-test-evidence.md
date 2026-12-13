# Probar una regla guardada con varios destinatarios

**Contrato.** La [API de la referencia](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/api.py) admite probar la regla completa o filtrar por `recipient_id`. En el [ensayo REST](project-alert-webhook-test.sh) se guardó una regla con dos webhooks genéricos y correo entre ambos. En la revisión `b1aa945f`, GoodSentry devolvió HTTP 422 al probar la regla completa.

**Observado y verificado.** El 13 de diciembre de 2026 UTC se usaron GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`), PostgreSQL 18.7 y [Sentry Go 0.50.0](../reference/fixture). En cada ejecución se mantuvieron la base, URL y DSN con un solo escritor a la vez. Se probaron los tres [casos de etiquetas](project-alert-tag-selection-evidence.md) indicados abajo.

| Destino | Resultado en ambos servicios | Registro del receptor |
| --- | --- | --- |
| Primer webhook | `sent` | HTTP 503 con `Fixture_tag` |
| Correo | `skipped` | Sin solicitud al receptor |
| Segundo webhook | `sent` | HTTP 204 con `Independent_tag` |

El estado `sent` indica que el destino respondió. Se comprobó que el 503 no impidiera el segundo envío. El [receptor aislado](project-alert-webhook-receipts.py) comparó los adjuntos completos de cada webhook con los de la referencia al volver, incluidos proyecto, título, enlace, versión y etiquetas. Cada destino recibió solo su etiqueta adicional. La selección del segundo por ID reprodujo su único envío. El ID de otra regla produjo una lista vacía. La cuenta externa obtuvo 404 y el token de lectura obtuvo 403.

La imagen ordinaria rechazó ambos destinos privados y devolvió un error por webhook. Los recibos de GoodSentry se verificaron con el [transporte de prueba limitado al receptor local](../../internal/portal/project_alert_test_api_test.go). Las pruebas manuales de GoodSentry comparten un plazo de 15 segundos por solicitud para las entregas. No se midieron receptores lentos ni otros tipos de chat. El envío automático a varios destinos queda pendiente.

| Caso | Evento leído al volver | Imagen local ordinaria |
| --- | --- | --- |
| `single` | `0f78885939534cadb8445985f560f5f8` | `sha256:a591267503c0f4e5a2dc31c1e63cc131ec10619e43e01e62e68d6761a9cb0df8` |
| `reverse` | `a20cb42742fb4dc8b34288af8e502695` | `sha256:79005b38712261ae673457d0f5bb158640e1965f55cf392f51defa8de6c1b310` |
| `triple` | `f1062a996e5944aabfdfde56c07e2f37` | `sha256:ebd0e3d318bcde92a0a2176fd52a5946d70a25cb730dc639a118e9b47c7dd51c` |

```sh
for caso in single reverse triple; do
  GOODSENTRY_WEBHOOK_TAG_CASE="$caso" bash verify/replacement/project-alert-webhook-test.sh 10.147.109.0/24 || exit 1
done
```
