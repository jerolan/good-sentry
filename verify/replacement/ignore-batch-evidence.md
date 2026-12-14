# Ignorar más de 50 incidencias abiertas por entorno

**Documentado.** El [cambio de estado en lote](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/api/issues.py#L552) admite el estado `ignored`. En `91779264`, al sustituir al servicio después del primer lote, GoodSentry dejó sin procesar la incidencia 52 del evento `c5b5d4e875b24b8d8f040cedd3527f05`.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió las capturas de [Sentry Go 0.50.0](../reference/fixture/main.go) (árbol `78a1feae90a18a41e206c009fe13bad365817ded`, blob `f11a05096f0e7b12e4934594ffa8b78f9c2f3251`) en batch-status y, para la organización, también en batch-status-other y batch-status-excluded. El PUT filtrado por entorno ignoró 50 de 51 abiertas y dejó una tarea. Para observar la entrega a GoodSentry, la referencia ejecutó temporalmente asginl después de las capturas. Se ensayó tanto el proyecto como la organización con dos proyectos explícitos y `query=is:unresolved`.

**Candidata verificada el mismo día.** GoodSentry #411 sobre `91779264` completó la tarea de la referencia, produjo una que la referencia completó al volver y consumió la propia sin reiniciar. El token de lectura recibió 403. GoodSentry rechazó una selección grande sin proyectos explícitos en la organización. En cada vuelta, el listado confirmó 50 ignoradas. La reapertura manual de una de las primeras 50, la captura posterior, el entorno qa y, donde correspondía, el tercer proyecto quedaron abiertos. Se consultaron sus eventos y el pendiente por ID.

| Alcance | Recorrido | Imagen local | Evento pendiente | Evento de qa |
| --- | --- | --- | --- | --- |
| Proyecto | Referencia a GoodSentry | `sha256:16cfd8638233810268728b991ccbe8f0ca20988e5f0c97a99e398f6e40043782` | `7c973734f62e4030b70c09593b28b78d` | `00e4dfe909f04ba998f975464d9d0d60` |
| Organización | Referencia a GoodSentry | `sha256:deb769faec7e08830485ad0815d8cc7c3f579fe69e7358c3b771f1b6590f4f5e` | `313ae301e83b4d86ab327438b448a354` | `c8c67cc3aad947a08c6bc6f8d17ae4eb` |
| Proyecto | GoodSentry a referencia | `sha256:c96db1ace0449afb57772994e17c8c9a094bfa28ed77d764d301a6f6e14fad0a` | `ae6d78a7380a4ae38dea632644fca82a` | `da799e3bae96412e86230ed6c5b4d543` |
| Organización | GoodSentry a referencia | `sha256:5c1bcbf56999e367e22a51b3dd131588bd371ac98a119ba96871d543e0f1a1a9` | `475d5959dc774c3199ccf3c2080f1b8a` | `fc9fa3f303c549d9a72f7c9e9e4d2dbd` |
| Proyecto | GoodSentry sin reinicio | `sha256:4ceba89f935840fda5f779dd5566ee932d87ea862451cd1fc73fd420ed4339d4` | `0d26759e41724a3eb1ed3784f9c701b6` | `d36f7beffaf74aa0a8fdb7de31f2d946` |
| Organización | GoodSentry sin reinicio | `sha256:592fb0f062a4cf9609431181793c06fc0c231986a15be643cddce8039f4be228` | `e43bca3ceada4fc981b3ddb8d8687c4f` | `78c79121b59a410eae3e453c62406cbd` |

Ejecutar `GOODSENTRY_TEST_STATUS_IGNORE=1 GOODSENTRY_TEST_STATUS_ENVIRONMENT=1 bash verify/replacement/issue-status-continuation.sh 10.147.109.0/24` y repetir con `--send` y `--self` antes de la subred. Repetir los tres con `GOODSENTRY_TEST_STATUS_PROJECTS=1`. Cada [ensayo](issue-status-continuation.py) alternó un escritor a la vez sobre PostgreSQL 18.7 con el mismo esquema e historial, URL y DSN, sin DDL adicional. La compilación local usó tmpfs para temporales y caché. Esta evidencia cubre la API. El navegador se evalúa por separado.

También se repitió la resolución entre dos proyectos con filtros de fechas, texto, nivel y etiquetas sobre `sha256:0733a85f1993d3c91fd0fca0136b8c2b993bc8e957d93be4ea5d3bbb758a93a3`. La referencia confirmó el evento pendiente `5e3e358df0384099af84f54563314c48` y todas las exclusiones al volver. La regresión completa de reemplazo conservó el esquema y permitió leer el evento nuevo `c8e5a8d3c55b44e0a97dcce15a77e021` en la referencia.
