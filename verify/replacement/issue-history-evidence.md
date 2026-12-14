# Historial de incidencias en la API y en el gráfico

**Documentado.** La [API](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L788) aplica una ventana móvil y agrupa por hora o día UTC. El [listado](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/issues/issues.service.ts#L158) muestra 24 horas o 14 fechas consecutivas, incluida la actual.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió `fd9a9218ae9442838eb02ee8f6483aea` de Sentry Go 0.50.0 (árbol de fixture `9a9e69e49e832494255394e5eb3ca3f03120abdb`) en notification-link-project. Antes del relevo, el [generador de muestras de la referencia](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/management/commands/make_sample_issues.py) creó otra incidencia, la 2, con 120 eventos espaciados tres horas durante 15 días. Ese comando gestiona sus propias particiones históricas al crear datos sintéticos. No se cambió el reloj.

| Vista de la incidencia 2 | Resultado en ambas aplicaciones y al volver |
| --- | --- |
| Total histórico | 120 eventos |
| 24 horas | 8 eventos en la API y en las barras |
| 14 días móviles | 112 eventos repartidos en 15 fechas UTC |
| 14 fechas visibles | 109 eventos. La primera fecha parcial, con 3 eventos, quedó fuera del gráfico. |

**Candidata verificada el mismo día.** GoodSentry `93c57d05` (`sha256:b38ebdc8be58f86aaa868210c14eb7c6d8a5072ab0fa72aaf827b6f0762f2941`) recibió `a435c625f5e04195aa3699496d7baee3` y una recurrencia `27d598c24788433d82d68ee2317dbb9c`. La referencia aceptó `71cc565497bf4761ad042cbcbc0c5093` al volver. El historial independiente se mantuvo en cada lectura por token y sesión. Chromium 156 y Playwright Core 1.56.1 verificaron los puntos y la selección al cambiar de periodo. El reparto diario depende de la hora del ensayo.

Ejecutar `GOODSENTRY_TEST_ISSUE_HISTORY=1 bash verify/replacement/organization-issue-link-browser.sh 10.147.109.0/24` con `PLAYWRIGHT_CORE_PATH` y `GOODSENTRY_TEST_CHROMIUM`. El [ensayo](organization-issue-link-browser.sh) alternó un escritor por vez sobre PostgreSQL 18.7 con la misma URL y DSN. Tras detener la referencia se registró la huella de esquema e historial `c92613a41fd9d2a781c0fe005e70d56fcffae7e6fc1936b64ed2865f2b7efc25`. Se conservó sin DDL adicional durante GoodSentry. La compilación local usó tmpfs para temporales y caché.
