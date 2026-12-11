# Última ocurrencia de un issue con archivo local

**Documentado.** [GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/events.py)
busca la última ocurrencia del issue en PostgreSQL. Si el issue queda sin
ocurrencias activas y el archivo está habilitado, busca por UUIDv7 dentro de
un día a cada lado de `last_seen`. El comportamiento se comparte entre la
ruta directa y la de organización.

**Referencia observada.** El 10 de diciembre de 2026, GlitchTip v7.0.0
(`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`)
recibió dos errores del SDK Go 0.50.0 bajo el mismo issue. Tras
[archivar los dos en la fixture](issue-archive-fixture.py), ambas rutas
seleccionaron el error más reciente, ID de SDK
`12e0677040644d5286fc432439a70ac8` y UUIDv7
`01a23179df457861b2b426aaea9d51e7`. GoodSentry `5d3e8575` devolvía 404
en ambas rutas de última ocurrencia. Su ruta por UUIDv7 ya abría el detalle.

**Candidato verificado.** El manifiesto local
`sha256:010691090f77fc6789fa343491a482792b7dedb96fa155e664ad0004dbc21eda`
devolvió el mismo detalle archivado por ambas rutas y pudo abrir la
ocurrencia anterior. Ingresó el error
`74bbc87603a04f6eb7cab773f1c11da1` con el DSN original y lo eligió
como última ocurrencia activa. GlitchTip también eligió el error activo al
volver a la misma PostgreSQL 18.7, URL, DSN y volumen. El [replay REST](archived-error-json.py)
verificó que seguían disponibles el detalle y JSON archivados, además de
los contextos Go de la ocurrencia activa. Se alternó un escritor a la vez.
