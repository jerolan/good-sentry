# Tendencias de issues por organización

**Contrato documentado.** El [cliente de 7.0.0](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/issues/issues.service.ts) solicita los IDs visibles como parámetros `groups` repetidos a [issues-stats](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py). El total histórico y los puntos de la ventana se muestran por separado. El selector ofrece `24h` y `14d`.

**Referencia observada.** El 13 de diciembre de 2026 UTC, GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió el evento SDK `c33ed238cbd248a890b4c116c14e161f` en el proyecto local notification-link-project. La serie predeterminada coincidió con 24 horas. Para 14 días el instante correspondió al inicio del día UTC. Cada serie activa sumó una ocurrencia y la inactiva fue nula. GoodSentry en `6fc31b53` respondió 401 a la comprobación de parámetros ausentes que la referencia rechazaba con 422.

**Candidato verificado.** La imagen `sha256:2ae30a941fc1f4944efd3eb27423ad69120f1e926ae1a9149bc57f8eff19ee30` devolvió los documentos previos completos, incluidas las fechas con precisión de microsegundos. El SDK produjo otro issue con `40aef6a219c541ea8d57e95f37edadae` y repitió el primero con `d589653c7d2e4570a3122c4ff5992e24`. La referencia recuperó los mismos documentos con totales 2 y 1, y tras `2ed08e3d67ab4ee1b40abb25c567ed16` pasó a 3 y 1. Se conservó PostgreSQL 18.7, la URL y el DSN, con un escritor por vez. La ingesta incrementa el agregado horario existente en la transacción del evento.

El [ensayo](organization-issue-link-browser.sh) usó Sentry Go 0.50.0, árbol de fixture `936c46ee5209eb33c73a9a730a73882c95cdeeea`, Chromium 156 y Playwright Core 1.56.1. Comparó por ID las respuestas con token y sesión, slug e ID de organización, IDs repetidos y ausentes, consulta inválida (422), acceso anónimo (401), permiso insuficiente (403) y otra organización (404). El orden entre issues no forma parte de la comparación.

La muestra abarca una sola hora. Quedan por medir límites históricos, series con varios intervalos, fusiones y la presentación de la gráfica en pantalla.

También pasó el [ensayo completo de reemplazo](replacement.sh) con esta implementación. El control del catálogo y el historial de migraciones no detectó cambios ni DDL adicional durante el corte local. El ensayo se limitó al entorno desechable.
