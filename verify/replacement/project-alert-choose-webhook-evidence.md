# Elegir un webhook para la prueba desde Alerts

**Observado.** El 13 de diciembre de 2026 UTC se guardaron un webhook, correo y un segundo webhook en una regla de GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`). En Chromium 156 con Playwright Core 1.56.1, el propietario abrió las acciones del tercer destinatario y envió una prueba por teclado. Hubo un POST al destino seleccionado. En `cc24a892` el propietario no tenía enlace para abrir la regla mixta en GoodSentry.

**Verificado.** La [prueba de navegador](project-alert-webhook-browser.mjs) abrió la regla en la imagen `sha256:bff39e18afde93a377bdc0905bdc86d609e2532d8da7704658d27c28fb5d2b24`. El selector ofreció los dos webhooks por host e ID, sin mostrar rutas. Se eligió el segundo webhook, ID 3. Abrir la página y cambiar de selección no enviaron avisos. Con el script bloqueado el botón quedó deshabilitado y la acción no apuntó a toda la lista.

El transporte ordinario bloqueó el destino privado y mostró el fallo. Con el transporte de pruebas limitado al receptor local, la solicitud de Chromium incluyó `recipient_id=3`. El receptor registró una sola entrega al destino elegido y el navegador mostró el resultado. Cambiar de selección retiró el resultado anterior. Un miembro sin permiso de escritura no tuvo acceso y una cuenta ajena recibió 404.

La referencia volvió a abrir la misma regla sin entregas adicionales. Se conservaron los tres destinatarios, la URL, la base PostgreSQL 18.7 y el DSN, alternando un solo escritor. Pasaron también la prueba de un destino y la edición de reglas individuales. La edición de listas desde el navegador queda pendiente.

```sh
GOODSENTRY_TEST_WEBHOOK_GROUP=enabled bash verify/replacement/project-alert-webhook-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-webhook-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-edit-browser.sh 10.147.109.0/24
```
