# Etiquetas del webhook cuando un issue reúne varios ambientes

**Referencia.** El [formato de avisos](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/webhooks.py) recoge etiquetas del issue. No especifica qué valor gana en caso de repetición. En [#346](project-alert-window-evidence.md) el receptor mostró un ambiente distinto en cada servicio.

**Observación.** El 13 de diciembre de 2026 UTC se compararon GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) y GoodSentry en bases locales de PostgreSQL 18.7. Se usó [Sentry Go 0.50.0](../reference/fixture) con la misma URL y DSN y un solo escritor cada vez. En cinco de las seis secuencias con varios valores, la revisión `1626b2af` mostró una etiqueta distinta de la referencia. La secuencia ABA reprodujo el fallo en la comparación estricta.

**Prueba manual.** En cada fila, el receptor aislado comparó los adjuntos del candidato y de la referencia al volver sobre el mismo issue, sin introducir eventos entre ambos envíos. Coincidieron título, enlace, color, formato, proyecto, servidor, ambiente, versión y etiqueta solicitada. Se conservó la restricción del transporte normal para direcciones privadas. La API devolvió cada evento al regresar.

Las letras indican el valor de ambiente y etiqueta personalizada en orden de llegada. A corresponde a `replacement`, B a `second`, C a `older`, D a `aardvark`, E a `another` y F a `third`. La versión usa el mismo valor con el prefijo `alert-receiver@`. Otro issue ya usaba C.

| Caso | Secuencia | Valor recibido en ambos | Primer evento del issue |
| --- | --- | --- | --- |
| `single` | A | `replacement` | `010b49fce4914d30b4638830daa93619` |
| `first` | ABA | `second` | `6dea9fc872dc41989fdeb19f77b4ff04` |
| `reverse` | ACA | `older` | `0b372a999b9d4b33a30ec14a85e77c30` |
| `repeat` | ADAA | `aardvark` | `3cf506ad19a2498eb10d14c9f4666588` |
| `twice` | ABB | `second` | `f24d9362865144118903d3eecbf132d0` |
| `triple` | AEFAE | `third` | `f7d924cd9d804f91954e607634fc21cc` |
| `back` | ABAB | `second` | `e301b3913a204ef6977a4cce567f8665` |

**Envío automático.** Se igualó el orden de los ambientes en los issues de ambos servicios. La regla solo contó eventos de `local-alert-evaluation`. En la ventana de tres minutos, tras caducar el evento inicial, ambos receptores mostraron `other-environment`. En la ventana de diez minutos, sin ese evento inicial, ambos mostraron `local-alert-evaluation`. En cada caso fue necesario el segundo evento reciente del ambiente elegido. La referencia recuperó las notificaciones sin duplicados. Las imágenes locales de los ensayos de tres y diez minutos fueron `sha256:864e86f2cb0b2ea6aa1a1d4cc25fa35f98266dbe69d84b096830dc8e34cc1e12` y `sha256:89c704646d97dce5034eefba1ca064c2c792ab4457126dc103485a88357bc607`, respectivamente.

**Alcance.** GoodSentry elige, para cada clave del último día disponible, el valor cuya primera aparición en el issue es más reciente según el UUID de recepción. Si faltan eventos usa el orden del valor para desempatar. Los ensayos cubren eventos disponibles del mismo día. No establecen una regla general de la referencia para datos archivados, varios días o empates en el mismo milisegundo.

```sh
for caso in single first reverse repeat twice triple back; do
  GOODSENTRY_WEBHOOK_TAG_CASE="$caso" bash verify/replacement/project-alert-webhook-test.sh 10.147.109.0/24 || exit 1
done
GOODSENTRY_AUTOMATIC_ALERT_EXPIRY=enabled bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD=2 bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
```
