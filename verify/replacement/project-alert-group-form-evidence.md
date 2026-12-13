# Guardar varios webhooks y correo desde Alerts

**Observado.** El 13 de diciembre de 2026 UTC, Chromium 156 con Playwright Core 1.56.1 creó una regla con el correo de equipo predeterminado y dos webhooks en GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`). La API devolvió la regla 3 con destinatarios 3, 4 y 5. En `f05b669a` GoodSentry carecía de un campo para el segundo destino.

**Verificado.** En la imagen local `sha256:f932f3f1252f425e8a646e306a592fea363271d28930263bb0ee6f58731b728a`, la [prueba de navegador](project-alert-webhook-create-browser.mjs) conservó la casilla de correo marcada y añadió dos webhooks. Se rechazaron un esquema de URL inválido, una URL equivalente a la primera y una de loopback. El usuario conservó las dos direcciones y la selección de correo para corregirlas. Un miembro sin permiso de escritura no pudo crear la regla.

La [verificación REST](project-alert-webhook-create-browser.py) comprobó que la regla 5 contenía los destinatarios 7, 8 y 9 en el orden esperado. Al regresar, la referencia devolvió la misma configuración y Chromium abrió el editor de esa regla y localizó las dos acciones de webhook. El ensayo usó una sola PostgreSQL 18.7, URL y DSN, alternando los escritores. Las direcciones reservadas se usaron para guardar la regla sin enviar avisos.

También pasaron la creación individual, la edición y la prueba de un solo webhook. La creación de una regla mixta no acredita su entrega automática por correo ni la edición de listas en el navegador.

```sh
bash verify/replacement/project-alert-webhook-create-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-create-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-edit-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-webhook-browser.sh 10.147.109.0/24
```
