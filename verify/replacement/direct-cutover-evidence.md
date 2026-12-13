# Arranque directo al alternar aplicaciones

**Documentado.** La [spec #9](https://github.com/jerolan/good-sentry/issues/9)
exige arrancar la imagen sobre la base existente. En los ensayos anteriores
un contenedor temporal también ejecutaba una comprobación de solo lectura.
El [control de arranque](direct-start.sh) ahora verifica la imagen, el comando
`/goodsentry serve` y la ausencia de selector de almacenamiento. Al detener
el servicio comprueba que sigue activo el mismo contenedor sin reinicios.

**Referencia observada.** El 13 de diciembre de 2026 UTC, GlitchTip v7.0.0
para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`)
recibió el evento `fb652dfebe7f40efb8cb8c12fba8448e` del proyecto `replacement/synthetic-backend`.
Al volver, la API autenticada abrió ese evento y el evento `4aac09727ffc40c3ac740d98adf419df`
recibido por GoodSentry. Ambos mostraron el mensaje
`goodsentry reference: synthetic backend exception` y el frame
`captureSyntheticException`.

**Candidato verificado.** La aplicación de `400ebeb0f3f1b83a52aee8efdac373411a111555`
leyó el evento previo y la nueva ocurrencia. El [ensayo integral](replacement.sh)
utilizó la imagen `sha256:7b6d85470dcc0a51c20790814d3ca1596af43ec9db299d9b559ea5e110051e07`. Cada ensayo arrancó una sola instancia
de GoodSentry después de detener la referencia y la detuvo antes de volver.
En cada recorrido se conservaron PostgreSQL 18.7, la conexión, la URL y el DSN.
El [cliente](../reference/fixture) usó Sentry Go 0.50.0 y el árbol
`936c46ee5209eb33c73a9a730a73882c95cdeeea`.

## Alerts en Chromium

Chromium 156.0.8078.4 y Playwright Core 1.56.1 recorrieron el portal de
ambas aplicaciones. Se comprobó la cancelación y el alcance del rol en
cada recorrido.

| Ensayo | Resultado al volver | Imagen de GoodSentry |
| --- | --- | --- |
| [Alta](project-alert-create-browser.sh) | Aparecieron ambas reglas nuevas. | `sha256:aea84a8e0a27226ebcc2d2641d44fed5ba995025ffe6ac2ce4479e010a465b27` |
| [Edición](project-alert-edit-browser.sh) | Aparecieron ambas reglas editadas y se conservó el webhook ajeno a la edición. | `sha256:6c85cb351d85dfb486ac0685c9371a86721d5e74a1cdec63cf3a5d445119d244` |
| [Eliminación](project-alert-delete-browser.sh) | Faltaban las reglas eliminadas y seguía visible la regla de control. | `sha256:72bd15d32ae9ab12e22dddf5c0ec5ed4d8340c0354e76c418338bd4d65c72022` |

El enlace del webhook guardado dirige a la prueba de envío de [#339](https://github.com/jerolan/good-sentry/issues/339).
El editor de correo rechaza ese destinatario. Se corrigió la expectativa
anterior de que la regla carecía de enlace.

Para repetir los ensayos locales con las rutas de Chromium y Playwright
configuradas, ejecutar desde la raíz del repositorio en subredes disponibles.

```sh
bash verify/replacement/project-alert-edit-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-create-browser.sh 10.147.109.0/24
bash verify/replacement/project-alert-delete-browser.sh 10.147.109.0/24
bash verify/replacement/replacement.sh 10.147.110.0/24
```

El servidor SMTP del ensayo integral es un receptor externo de prueba.
La entrega automática y el arranque directo se verificaron en recorridos
distintos. La prueba conjunta de la imagen final y el corte autorizado
siguen pendientes en [#12](https://github.com/jerolan/good-sentry/issues/12).
