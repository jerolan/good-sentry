# Detalle REST de una ocurrencia archivada

**Documentado.** En [GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/events.py)
la ruta directa de un issue y la ruta de organización pueden abrir una
ocurrencia archivada por el UUIDv7 de servidor. El detalle normalizado
conserva las entradas, el proyecto y el ID del SDK.

**Referencia observada.** El 8 de diciembre de 2026, GlitchTip v7.0.0
(`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`)
ingresó el error `e4f0db63475141849cdc2a85e110dd94` con el SDK Go 0.50.0.
La [fixture local de archivo](issue-archive-fixture.py) lo pasó a Parquet.
Ambas rutas REST devolvieron el mismo detalle por UUIDv7
`01a22206ca7d7811bf8b4ae3b3165555`, con el issue, proyecto, stack y enlaces
anterior y siguiente nulos. La fecha archivada `dateCreated` se devolvió sin
sufijo de zona. GoodSentry `776bfee8` respondía 404 por ambas rutas.

**Candidato verificado.** El manifiesto local
`sha256:202bb2ad9c5992752188ef39af5f37d9c9b1a7c976b2d586f5b476400fb876b6` devolvió
el mismo documento de detalle por ambas rutas y el mismo JSON de [#317].
GlitchTip volvió a leer ambos documentos y la ocurrencia nueva
`6bb363a5f8b84846a64dec56f4b2bcb5` enviada a GoodSentry con el DSN original.
Se conservaron PostgreSQL 18.7, URL, DSN y volumen de archivo. Solo hubo un
escritor a la vez y el candidato montó el archivo de solo lectura.

El [replay REST](archived-error-json.py) compara el documento archivado
completo. En el detalle de la nueva ocurrencia activa coincidieron los IDs,
proyecto, issue, título, tipo, entradas y tags. Queda pendiente la diferencia
en `contexts` de esa ocurrencia activa.

[#317]: archived-error-json-evidence.md
