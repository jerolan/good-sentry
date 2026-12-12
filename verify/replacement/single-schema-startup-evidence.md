# Arranque normal sobre la PostgreSQL existente

**Documentado.** La [spec #9](https://github.com/jerolan/good-sentry/issues/9)
requiere un esquema PostgreSQL, el mismo origen y DSN al alternar los
servicios, y Alerts disponible desde una sesión autorizada. El [mapa
funcional](../../docs/feature-map.md) fija GlitchTip v7.0.0 y su artefacto.

**Referencia observada.** El 12 de diciembre de 2026, GlitchTip v7.0.0 sobre PostgreSQL
18.7 recibió una excepción del SDK en cada una de dos organizaciones.
La referencia mostró Alerts para el propietario y el miembro en
Chromium, con aislamiento para la cuenta ajena. El candidato anterior
`759089a9` falló su comprobación de esquema al arrancar sobre la
base existente de su corrida sin el selector de almacenamiento.

**Candidato verificado.** El 12 de diciembre de 2026, el [smoke público](../candidate/smoke.sh)
ejecutó GoodSentry en la imagen `sha256:f11b671da34135e715dc1531c54a2df67c18ba6346dcbe4ee1111d7e7f88d9b6` con la entrada
predeterminada de su Dockerfile. El arranque rechazó una base vacía y
una variante de esquema con una tabla de alertas incompleta. Aceptó la
base existente, conservó la configuración del SDK y permitió iniciar
sesión, abrir los proyectos y ver sus reglas correspondientes. Ambos
DSN aceptaron eventos nuevos. Después de reiniciar el candidato y de
volver a GlitchTip, se leyeron los mismos cuatro IDs, la excepción y el
frame `captureSyntheticException`. También se comprobó el aislamiento
con las cuentas y tokens de los proyectos de control.

- `startup-primary` · `15c37ff63c29469784d4d8f7c2937a2d`
- `startup-primary` · `5740eff2e79e41d38218a78de9f9ad58`
- `startup-control` · `5f51fb8b27d34700851ff2c3c26a0856`
- `startup-control` · `c321b6f3311b44bc96517dc95d3b7c2d`

La [prueba en Chromium](project-alerts-browser.sh) usó la imagen
`sha256:b79de051ea84696a3b148324f5621f72663cc0729877b125d94f86fed03c2578`. GoodSentry abrió Alerts por teclado desde un proyecto
autenticado con la cuenta existente. Se comprobaron los roles de
propietario y miembro, el proyecto vacío, el límite del catálogo y el
rechazo de acceso a otro proyecto. GlitchTip volvió a abrir la vista.

Cada ensayo alternó un escritor y conservó PostgreSQL, URL y DSN. El
arranque de GoodSentry se ejecutó sin migración previa ni variable de
selección de almacenamiento. Las pruebas fueron locales. El corte en
Railway se rige por la autorización separada de #9.

Chromium 156.0.8078.4, Playwright Core 1.56.1, Sentry Go 0.50.0 y fixture
`936c46ee5209eb33c73a9a730a77882c95cdeeea`.
