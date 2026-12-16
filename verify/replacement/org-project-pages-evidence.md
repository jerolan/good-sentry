# Proyectos por organización desde el navegador · #487

**Documentado.** El [cliente web fijado](https://gitlab.com/glitchtip/glitchtip-frontend/-/tree/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app) distingue Projects del catálogo en ajustes. El [catálogo REST con sesión](project-list-session-evidence.md) es un recorrido distinto. Esta prueba entra por el menú del navegador.

**Observado el 16 de diciembre de 2026 UTC.** GlitchTip 7.0.0, digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`. La cuenta propietaria creó North Lab y South Lab con un equipo web en cada organización. Creó Polar en la primera y Solar en la segunda mediante la API de equipos. Ambos proyectos usaron Go y carecían de eventos.

| Entrada en North Lab | Tras elegir South Lab y recargar | Datos comprobados en South Lab |
| --- | --- | --- |
| `/north-lab/projects` | `/south-lab/projects` | Solar, Go y No events yet |
| `/north-lab/settings/projects` | `/south-lab/settings/projects` | Los mismos datos, además de #web y la indicación de creación |

**Verificado.** En `a862ec3e` faltaba el enlace al primer catálogo. [Chromium](organization-selection.cjs) comprobó en los tres turnos que Polar aparecía sin Solar en North Lab y Solar sin Polar en South Lab. Desde ambas listas abrió `/south-lab/settings/projects/solar` y encontró Solar como valor del formulario. GoodSentry devolvió 404 al pedir ese proyecto bajo North Lab y al consultar ambos catálogos en una organización desconocida. Las rutas resuelven la organización y el proyecto juntos y usan los permisos del formulario existente.

**Alcance.** Se comprobó la apertura de los ajustes sin guardar cambios. Las ediciones y el alta tienen pruebas independientes. La presentación de proyectos con actividad, los demás nombres de plataforma y los catálogos grandes quedan fuera de este ensayo.

**Reproducción.** Ejecutar `bash verify/replacement/password-session.sh --organization-selection` con Docker, Python 3, Node, Chromium y Playwright Core. Para instalaciones externas definir `GOODSENTRY_TEST_CHROMIUM` y `PLAYWRIGHT_CORE_PATH`. Se mantuvieron la URL y PostgreSQL 18.7, con un solo escritor y el mismo esquema `6d7a7537644c566c2df55af4d40f0e3189ef38671e639591421e6fe7c63b3afb`.

**Regresión.** Pasaron `go test ./...`, `go vet ./...`, los recorridos de contraseña, TOTP, recuperación y WebAuthn del mismo script y el ensayo de `verify/replacement/replacement.sh 10.147.110.0/24`. La referencia leyó el evento `2e0a3b3b558f495cb14d7f6b30aa3719` de sentry-go 0.50.0 con fixture `12d730d20c69e7952e8522f85f04bca38bc0d233`. Misma base, URL y DSN, con huella de esquema e historial `475b5895ae78388e57835c891c686fc70ac04c524d0d47da0cceab425090886a` sin DDL adicional. Por espacio, los ensayos locales montaron el binario `61180b3b389460aaa70a35c7c57923849e9a3c917d2e400dd2acee6297c2431b` en solo lectura en la imagen `sha256:2f2886ac534fd2065e5649a32ee2aabb11f80256a4ed3a148b3c5c8c9ec16f78`. CI construye la imagen habitual y comprueba los catálogos vacíos desde una cuenta autenticada. La prueba interactiva con dos membresías se ejecutó localmente.
