# Contextos del SDK Go en el detalle REST

**Documentado.** GlitchTip v7.0.0 aplica un [esquema de contextos conocidos](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/shared/schema/contexts.py)
al [detalle de un evento](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/schema.py).
Los detalles por proyecto e issue muestran una proyección del evento.
La exportación JSON conserva los atributos almacenados.

**Referencia observada.** GlitchTip v7.0.0
(`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`)
expuso `device`, `os`, `runtime` y `trace` con su campo `type` en el
detalle. El SDK Go 0.50.0 envió campos internos como `num_cpu` y
`go_maxprocs`. La referencia los conservó en el JSON crudo del evento
escrito por GoodSentry `114ef1ef`, pero los omitió en el detalle. Esa línea
base de GoodSentry devolvía los contextos sin esa proyección.

**Candidato verificado.** El 10 de diciembre de 2026, el manifiesto local
`sha256:479f92eae7df057c223b3b9ad8bea63c487d7d707afc618654348e22419581f8` devolvió
los mismos cuatro contextos normalizados en ambas rutas. Al volver a
GlitchTip, coincidieron también el JSON crudo y los identificadores de
traza y span. El ensayo mantuvo PostgreSQL 18.7, la URL y la DSN original.
Cada aplicación escribió durante su turno. La [prueba del reemplazo](archived-error-json.py)
hace las mismas aserciones para una ocurrencia activa.

La evidencia cubre el evento de la fixture Go. Las combinaciones de campos
opcionales, coerciones y otros tipos de contexto quedan pendientes.
