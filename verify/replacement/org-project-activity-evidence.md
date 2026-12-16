# Último evento e incidencias abiertas en Proyectos · #488

**Documentado.** El [cliente web fijado](https://gitlab.com/glitchtip/glitchtip-frontend/-/tree/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app) presenta la actividad por proyecto. La prueba amplía el [catálogo sin eventos](org-project-pages-evidence.md) con el [cliente de navegador](organization-selection.cjs) y el [emisor Go](../reference/fixture/main.go).

**Observado el 16 de diciembre de 2026 UTC.** GlitchTip 7.0.0, digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`. Chromium abrió `/north-lab/projects`. La página solicitó incidencias del proyecto con `query=is:unresolved` y, por separado, con `sort=-last_seen`. Dos excepciones del mismo grupo mostraron una incidencia sin resolver. En una comprobación aparte, resolverla por REST dejó cero pendientes y la hora relativa del último evento siguió visible.

**Verificado.** En `34d89644` la sesión recuperó los dos eventos por ID, pero faltó el contador. Con el cambio, la candidata mostró una incidencia, luego cero al resolverla y una al recibir una excepción distinta. Chromium pulsó el contador en cada estado y comprobó que el filtro de pendientes mostraba solo el primer grupo, luego la lista vacía y finalmente solo el segundo grupo. Los dos catálogos mostraron las etiquetas Python, JavaScript, React, Node.js, C# y Java. Los seis proyectos nuevos sin tráfico conservaron el estado vacío. En South Lab, Solar no heredó la actividad de Polar. El control de retorno a v7 recuperó los tres eventos y una incidencia abierta.

| Servidor activo en Polar | ID del evento | Grupo |
| --- | --- | --- |
| v7 | `816328e1d2d24bb98c7f4ddc950de270` | 1 |
| v7 | `ce6f8658e7394ceebc919ed18b0ee07e` | 1 |
| GoodSentry | `d73d5cc958f24031956069d2ddc5c0b6` | 2 |

El emisor fue sentry-go 0.50.0, fixture `12d730d20c69e7952e8522f85f04bca38bc0d233`. La API autenticada de Polar permitió comprobar el ID, el mensaje de excepción sintética original o distinto y el marco `captureSyntheticException`. El cliente comprobó la misma huella del DSN en cada turno y mantuvo el DSN fuera del registro. Se conservó una única PostgreSQL 18.7 con el esquema `6d7a7537644c566c2df55af4d40f0e3189ef38671e639591421e6fe7c63b3afb`.

**Reproducción.** Ejecutar `bash verify/replacement/password-session.sh --organization-selection` con Docker, Go, Python 3, Node, Chromium y Playwright Core. Para instalaciones externas definir `GOODSENTRY_TEST_CHROMIUM` y `PLAYWRIGHT_CORE_PATH`. El ensayo usa solo loopback. La gráfica temporal, el resto de plataformas y la paginación no están cubiertos por esta prueba.

**Regresión.** Pasaron `go test ./...`, `go vet ./...`, los recorridos de contraseña, TOTP, recuperación y WebAuthn del mismo script y el ensayo de `verify/replacement/replacement.sh 10.147.110.0/24`. La referencia leyó el evento `0f0f10482b3841ab840e8193540c14a2` de sentry-go 0.50.0 con fixture `12d730d20c69e7952e8522f85f04bca38bc0d233`. Misma base, URL y DSN, con huella de esquema e historial `1e0eca4fa2d3e8c855c218011095916b8cbaa0791ffd9c9ad17ff50cac03f463` sin DDL adicional. Por espacio, los ensayos locales montaron el binario `7f86db598390cca13ecf949e873a6be06e02453a11a2daee367c216bc448e92e` en solo lectura en la imagen `sha256:2f2886ac534fd2065e5649a32ee2aabb11f80256a4ed3a148b3c5c8c9ec16f78`. CI construye la imagen habitual y comprueba los catálogos vacíos desde una cuenta autenticada. La prueba interactiva con dos membresías se ejecutó localmente.
