# Cambiar el estado de una selección de varios proyectos

**Documentado.** La [selección de filas de la interfaz](https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/issues/issues.service.ts#L301) envía un parámetro `id` por incidencia y un cuerpo con `status` al [PUT de la organización](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L495). En `234fbe7d` esa solicitud con dos incidencias de distintos proyectos devolvió 422 en GoodSentry.

**Referencia observada el 13 de diciembre de 2026 UTC.** GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) resolvió juntas las dos incidencias seleccionadas. Al volver leyó que GoodSentry las había marcado como ignoradas y pudo reabrir ambas.

**Candidata verificada en desarrollo.** GoodSentry (`sha256:f11864c968bf2a5331a78d539c3b4be71e527f382c43dea11f46f7be3a4d7bc8`, cambios de #367 sobre `7b5baeaf`) leyó el estado resuelto y cambió ambos registros a ignorado. El [cliente REST](organization-issue-link-browser.py) comprobó por separado cada detalle y el evento en su proyecto. El [ensayo local](organization-issue-link-browser.sh) se ejecutó con `bash verify/replacement/organization-issue-link-browser.sh 10.147.109.0/24`, Sentry Go 0.50.0 (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`), una PostgreSQL 18.7, la misma URL y los DSN originales. Solo hubo un escritor a la vez.

| Proyecto | Evento del SDK | Resultado observado |
| --- | --- | --- |
| selection-one | `879f8ce5bb88451484fdad7cda86512f` | Abierto → resuelto → ignorado → abierto |
| selection-two | `64ee8457fcb24c3593b06fbd754356a5` | Abierto → resuelto → ignorado → abierto |
| selection-two | `fe711b3849644b17b9c3d549c8b58e97` | Permaneció abierto fuera de la selección |

Los dos servicios mantuvieron intacta una incidencia de otra organización incluida en la solicitud. Rechazaron el token de lectura (403), la ruta de otra organización (404) y la fusión entre proyectos (400). Se releían los estados tras los rechazos.

La ruta de GoodSentry admite hasta 50 IDs explícitos sin filtros adicionales. La candidata rechazó las solicitudes sin IDs y con filtros de entorno o búsqueda (422). La selección de todos los resultados filtrados y la asignación quedan pendientes. El ensayo cubre la llamada REST que usa la interfaz. La selección visual entre proyectos requiere evidencia propia.
