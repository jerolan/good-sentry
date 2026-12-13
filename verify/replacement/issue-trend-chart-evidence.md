# Tendencias en el listado de issues

**Contrato documentado.** La [vista de issues de 7.0.0](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/issues/issues-page/issues-page.html) presenta la tendencia de cada error. El usuario cambia entre las últimas 24 horas y 14 días. La [API de series](organization-issue-stats-evidence.md) distingue el volumen del periodo y el total del issue.

**Referencia observada.** El 13 de diciembre de 2026 UTC, Chromium 156 y Playwright Core 1.56.1 abrieron el listado de GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) a 1600 píxeles de ancho. La barra del evento `5c5aeafbdec94828bf6971356b6ea542` coincidió con el instante y volumen de la API. El cambio de 24h a 14d y de vuelta mantuvo la selección. GoodSentry en `636fffa5` no mostraba la columna.

**Candidato verificado.** La imagen `sha256:1932f7f6894375e20ddb711b413754bed7e3e98f18e8767cf05a3c1cd6abc693` recibió otro error (`068ad4dac0bc416d8b95e5e2e7670213`) y una repetición del primero (`be03a1eecd404ce4a38ab1d52802f02f`). El [ensayo de navegador](organization-issue-link-browser.mjs) comprobó los 24 intervalos horarios o los 14 diarios, la etiqueta de la barra y el detalle por teclado en los dos issues. La selección se conservó al cambiar el periodo, recuperar una consulta tras un 503 simulado en Chromium y usar el teclado a 390 píxeles. La tabla permite desplazamiento horizontal interno.

Al volver, la referencia leyó los documentos de ambos issues, aceptó `531dd1b240f043b6a4d5826a11f4da41` y mostró las barras con 3 y 1 eventos. El [ensayo](organization-issue-link-browser.sh) usó el proyecto notification-link-project, Sentry Go 0.50.0 (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`), la misma PostgreSQL 18.7, URL y DSN, con un escritor por vez. La primera muestra ocupa una hora y un solo proyecto. La prueba de pantalla estrecha y reintento corresponde a GoodSentry.

## Cambio real de hora UTC

Se repitió el ensayo con `GOODSENTRY_TEST_CROSS_HOUR=1`. Esta opción del verificador externo espera hasta la siguiente hora UTC después de la primera captura. No modifica el reloj ni las marcas de tiempo. El 13 de diciembre se esperaron 452 segundos. Se mantuvieron las mismas comprobaciones de navegador.

- La referencia recibió `a2d406ecb0ea414c9a1c7f13ef7a37ff` durante la hora de las 08:00 UTC.
- La candidata `sha256:47a55b08cbf2f1d3e69895220eefe45e47a15f42d5710dee4421b07c0fbead8f` registró el nuevo issue `6a33eb83e8b34f88b9c731312cd518bf` y la repetición `db96bfb5998b47d882e2749835dd5ac6` durante la hora de las 09:00. En el issue original devolvió una ocurrencia por hora y dos en el día.
- La referencia recuperó ambas barras. La captura `1fc5cf64e94a4cfcb98257e9f5556253` elevó la segunda a dos y el día a tres. El segundo issue conservó una ocurrencia. No se cruzó la medianoche.
