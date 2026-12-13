# Editar un webhook genérico desde Alerts

**Documentado.** El [editor de la referencia](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/projects/project-detail/project-alerts/alert-edit/alert-edit.component.html)
ofrece editar un destinatario guardado. La [API del proyecto](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/api.py)
permite contrastar la regla y sus destinatarios antes y después de guardar.

**Referencia observada.** En GlitchTip v7.0.0 para Linux amd64
(`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`),
el propietario canceló una edición y luego cambió la URL del webhook.
La regla `3` conservó su identidad y sus condiciones. El
destinatario `2` se sustituyó por `6`. El nuevo destino
tenía la lista de etiquetas vacía, aunque el original incluía `release`.
La revisión anterior de GoodSentry, `347e71a3`, mostraba la regla pero
su editor respondía HTTP 422.

**Candidato verificado.** La [prueba en Chromium](project-alert-edit-browser.sh)
usó la imagen `sha256:4336171c79cacddd47bbea6fa61829a49cfa8cd270087164b7e0390c0b86900c`. Se comprobó que la cancelación y los intentos con
una dirección vacía, un esquema no admitido y una dirección local no
cambiaron la regla. El formulario advierte del efecto sobre las etiquetas.
Al cambiar la URL de la regla `4`, el destinatario pasó de
`3` a `9` y las etiquetas quedaron vacías. El enlace de
prueba siguió disponible. La regla con correo y webhook permaneció intacta.
El editor rechazó a un miembro sin permisos de escritura y a un usuario
externo a la organización.

En GoodSentry, una pestaña que aún tenía abierto el destino anterior
recibió HTTP 409 al intentar guardar tras el cambio. La API y el editor
de la referencia confirmaron la nueva URL al volver. La comprobación de
la pestaña desactualizada es una garantía adicional de GoodSentry.

## Reproducción

El 13 de diciembre de 2026 UTC, Chromium 156.0.8078.4 y Playwright Core
1.56.1 recorrieron el proyecto `alert-edit-app`. Se alternó un solo
escritor sobre la misma PostgreSQL 18.7, URL y DSN. El ensayo usó
destinos reservados bajo `.invalid` y verificó los datos mediante
`/api/0/projects/{org}/{project}/alerts/`.

```sh
bash verify/replacement/project-alert-edit-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-webhook-create-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-webhook-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-delete-browser.sh 10.147.109.0/24
bash verify/replacement/replacement.sh 10.147.110.0/24
```

También pasaron el alta, la prueba de envío al receptor aislado, la
eliminación y el [reemplazo integral](replacement.sh) con la imagen
`sha256:7a72d035fb50c8143717a70ba0957400a3179ad1739337e858554d0cb0d92cf8`. La edición de múltiples destinatarios y la selección manual
de etiquetas desde el navegador siguen en [#24](https://github.com/jerolan/good-sentry/issues/24).
