# JSON REST de una ocurrencia de error archivada

**Documentado.** La [ruta fijada de GlitchTip v7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/events.py)
lee el JSON de un error por su UUIDv7 de servidor cuando el evento está en Parquet. La ruta conserva la autorización del issue.

**Referencia observada.** El 7 de diciembre de 2026, GlitchTip v7.0.0
(`sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`)
recibió el evento `3842f26c043e443597c29dfc716f4bbe` del SDK Go 0.50.0.
La [fixture descartable](issue-archive-fixture.py) usó el escritor fijado para
archivarlo. El JSON autenticado por UUIDv7 `01a22206ca7d70f8aca4656c4f4dc8bf`
conservó el ID del SDK, proyecto, tipo, nivel, hashes y el frame
`captureSyntheticException`. El ID del SDK obtuvo 404 cuando quedó solo en
Parquet. La línea base `223d47fc` devolvió 404 para el UUIDv7 archivado.

**Candidato verificado.** La imagen local del candidato, manifiesto
`sha256:31d1335659e302e82e35b76bcb57308a3ee98082e9ed3d0f20c4e751debbe0cc`, devolvió
el mismo documento JSON completo. Luego recibió la ocurrencia
`316a544d3c1c42aa95084d5e96911730` con la DSN original. GlitchTip leyó el JSON
archivado y el JSON de esa ocurrencia nueva al volver a la misma PostgreSQL
18.7, origen y volumen. El [replay REST](archived-error-json.py) compara ambos
documentos directamente. Los servicios escribieron por turnos. GoodSentry
montó el volumen de archivo en modo de solo lectura.

La comprobación cubre la lectura REST por UUIDv7 en el archivo local. Para
la navegación archivada en navegador, véase [la evidencia del issue](issue-archive-evidence.md).
