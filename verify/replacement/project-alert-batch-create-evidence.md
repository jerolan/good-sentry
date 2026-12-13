# Crear reglas con varios destinatarios por REST

**Documentado.** La [API de la referencia](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/api.py) recibe una lista de destinatarios al crear una regla. El 13 de diciembre de 2026 UTC el [ensayo de alta](alert-rule-create.py) usó GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`), PostgreSQL 18.7 y el cliente REST local. Se alternaron los servicios con un único escritor, la misma URL y el mismo DSN.

**Observado.** La referencia aceptó dos webhooks y otra lista que intercalaba correo estándar. En la aplicación de `3a2138d9` la primera comprobación de permisos con la pareja de webhooks devolvió HTTP 422 donde la referencia daba 403 al token de lectura.

**Verificado.** La imagen local `sha256:14522843a865e6bebc993b208f57c3f111b64f3c663ef73e3945c070c5221520` creó la regla y todos los destinatarios en una sola sentencia. El proyecto quedó sin altas parciales al incluir una segunda URL inválida. En GoodSentry se comprobó también una dirección de loopback y una URL duplicada tras normalizarla. El token de lectura recibió 403 y el de otra organización recibió 404 en ambos servicios.

| Alta | Regla | IDs de los destinatarios en orden |
| --- | --- | --- |
| Referencia, dos webhooks | 5 | 4, 5 |
| Referencia, webhook, correo y webhook | 6 | 6, 7, 8 |
| GoodSentry, dos webhooks | 12 | 12, 13 |
| GoodSentry, webhook, correo y webhook | 13 | 14, 15, 16 |

Al volver, la referencia devolvió las cuatro reglas con los mismos IDs, configuraciones vacías y etiquetas. El primer webhook conservó `environment` y el segundo `release`. Se normalizaron los hosts y los puertos predeterminados. Los destinos de ejemplo se usaron solo para guardar configuración.

Se repitieron en Chromium las pruebas de [alta](project-alert-create-browser.sh), [edición](project-alert-edit-browser.sh), [alta de webhook](project-alert-webhook-create-browser.sh) y [envío manual](project-alert-webhook-browser.sh) con las reglas individuales. Las listas se probaron por REST con el [ensayo de reemplazo](replacement.sh). Quedan pendientes la edición de listas por REST y su gestión en el navegador.
