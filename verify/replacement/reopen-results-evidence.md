# Reabrir todas las coincidencias de un proyecto desde el navegador

**Documentado.** La [acción Mark unresolved](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/issues/issues-page/issues-page.html#L86) permite ampliar la selección a los resultados filtrados. En `2540726d` faltaba esta acción para más de 50 filas.

**Referencia observada el 14 de diciembre de 2026 UTC.** Chromium 156.0.8078.4 y Playwright Core 1.56.1 seleccionaron 50 filas visibles en GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`). Después de cancelar y repetir, un PUT sin IDs reabrió las 51 incidencias de batch-status con `is:resolved color:green pears` y entorno reference-test. Se repitió con `is:ignored` en otro ensayo. Se generaron los eventos con [Sentry Go 0.50.0](../reference/fixture/main.go) (árbol `78a1feae90a18a41e206c009fe13bad365817ded`). La prueba restableció el estado inicial por ID antes de cada relevo.

**Candidata verificada el mismo día.** GoodSentry #414 sobre `2540726d` mostró las 51 filas. La confirmación indicó qué estado, etiqueta, texto y entorno se aplicarían. Cancelar evitó el PUT. El reintento tras un 503 simulado mantuvo los filtros aplicados aunque se editaron texto y entorno sin confirmar. La referencia confirmó las 51 reabiertas en cada vuelta y conservó los controles de otro estado, etiqueta, texto y entorno. También se repitieron las dos acciones para abiertas.

| Acción | Imagen local de GoodSentry | Primer evento | Último evento | Evento de otro estado |
| --- | --- | --- | --- | --- |
| Reabrir resueltas | `sha256:ac29c3ffa2e5ba62ba88127512186c53300c7246b8570c8825f108d03c660604` | `0842251ecf304110aab0154b66008d69` | `b18540a8ddc24a18a9973e2d1f5f3782` | `34a7f2567ab64077bd8599f8ecb57190` |
| Reabrir ignoradas | `sha256:c820f9066281cb7fd6e623a1af0939bf0c5884f14ef8b81f920ac2a70e6394d7` | `2d45e818a20146b4a58c09d39792e308` | `b3cc28624f874a3c8f85136ef8b72b48` | `b9dddb95e14d423bb7c47bbd7f619c36` |
| Ignorar abiertas | `sha256:1dfeba4111d9c9e0163777b88f7e7e4ddb05a9838ae48c4d37aedd843328d9ee` | `8b118b94c8e34652a385326f5fda2355` | `49c5a7c2009a43218930e41c7689c7b7` | `a1587d9c0acd4e6f8791b3d525b88f65` |
| Resolver abiertas | `sha256:1914c64ce970ee8ca52b318568cd047ad578c4120e6f8697b28744c40bd9e77f` | `f7fcb663b5c74f01b3e9d9a9028e8802` | `73b3e9c1e3234c61af340ba24c170c36` | `577319459f474800a2583d9e25d542f8` |

Ejecutar `GOODSENTRY_TEST_REOPEN_FROM=resolved GOODSENTRY_TEST_RESOLVE_PAGE=1 GOODSENTRY_TEST_STATUS_ENVIRONMENT=1 GOODSENTRY_TEST_RESULTS_TEXT=1 GOODSENTRY_TEST_RESULTS_TAG=1 bash verify/replacement/issue-status-continuation.sh --self 10.147.109.0/24` con `PLAYWRIGHT_CORE_PATH` y `GOODSENTRY_TEST_CHROMIUM` para el [recorrido](issue-results-browser.mjs). Para las otras tres filas sustituir la primera variable por `GOODSENTRY_TEST_REOPEN_FROM=ignored`, `GOODSENTRY_TEST_STATUS_IGNORE=1` o eliminarla, respectivamente. Cada ensayo mantuvo PostgreSQL 18.7, esquema e historial sin DDL nuevo, URL y DSN con un escritor por vez. La compilación local usó tmpfs para temporales y caché.
