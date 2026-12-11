# Detalle REST de una ocurrencia archivada por proyecto

**Documentado.** [GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/events.py)
puede abrir por UUIDv7 un error en Parquet desde la ruta de detalle de su
proyecto. La ruta admite slug o ID de organización.

**Referencia observada.** El 11 de diciembre de 2026, GlitchTip v7.0.0
(`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`)
recibió el evento `2ab6022d90ef444e9ea3b75787bef8c7` con el SDK Go 0.50.0.
La [fixture](issue-archive-fixture.py) lo pasó a Parquet. La ruta de proyecto
devolvió por ambas formas de organización el mismo detalle que la ruta del
issue autorizado, incluido el UUIDv7
`01a23179df45737aaaec739789ba920c`. GoodSentry `617a5181` devolvía 404
por la ruta de proyecto para ese estado archivado.

**Candidato verificado.** El manifiesto local
`sha256:bf8350e13474d4419009f4d1c5d24b12c56daa4cb624f75a6327560a0e4b4bbf`
devolvió el mismo documento por las dos formas de la ruta de proyecto.
La implementación comprueba que el issue vigente pertenece al proyecto
autorizado de la organización. El [replay](archived-error-json.py) comparó
ambos documentos con el detalle del issue y conservó el JSON archivado.
GlitchTip volvió a leer la ocurrencia archivada y la nueva
`ec5b201c2b074d2ab07389396c42de46` sobre la misma PostgreSQL 18.7, volumen,
URL y DSN. El volumen se montó de solo lectura en GoodSentry. Se alternó
un escritor a la vez.
