# Cambiar de organización sin salir de la sección · #486

**Documentado.** El [frontend fijado](https://gitlab.com/glitchtip/glitchtip-frontend/-/tree/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app) organiza las páginas de administración y rendimiento por organización. Este ensayo amplía el [cambio desde el panel y Logs](org-selection-evidence.md).

**Observado el 16 de diciembre de 2026 UTC.** GlitchTip 7.0.0, digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`. Una cuenta ordinaria creó North Lab y South Lab por REST. En Chromium, abrir cada sección de North Lab y elegir South Lab conservó la sección. Tras recargar, el selector mostró South Lab. La entrada `/north-lab/performance` abrió el catálogo de grupos de transacciones.

**Verificado.** En `09b595bd` faltaba el selector en Ajustes generales. En la candidata [Chromium](organization-selection.cjs) repitió la selección en las cuatro páginas. Comprobó las dos opciones, la URL, el nombre seleccionado tras recargar, el destino indicado abajo y la ausencia de formularios dirigidos a North Lab. La vuelta a v7 conservó las dos membresías y reprodujo los cuatro cambios.

| Sección abierta en North Lab | Ruta después del cambio | Comprobación adicional en GoodSentry |
| --- | --- | --- |
| General | `/south-lab/settings` | Destino del formulario de nombre |
| Teams | `/south-lab/settings/teams` | Enlace New team |
| Members | `/south-lab/settings/members` | Enlace Invite Member |
| Performance | `/south-lab/performance/transaction-groups` | Organización del catálogo y enlace Performance |

**Alcance.** Esta prueba verifica la navegación. No envía los formularios ni demuestra continuidad de filtros o de una transacción individual. Al cambiar de organización, GoodSentry abre la sección sin conservar identificadores de la anterior. El selector de estas secciones solo se muestra si hay otra organización disponible.

**Reproducción.** Ejecutar `bash verify/replacement/password-session.sh --organization-selection` con Docker, Python 3, Node, Chromium y Playwright Core. Para instalaciones externas definir `GOODSENTRY_TEST_CHROMIUM` y `PLAYWRIGHT_CORE_PATH`. La referencia y la candidata alternaron sobre una única PostgreSQL 18.7 y la misma URL. Huella del esquema antes y después `6d7a7537644c566c2df55af4d40f0e3189ef38671e639591421e6fe7c63b3afb`.

**Regresión.** Pasaron `go test ./...`, `go vet ./...`, los recorridos de contraseña, TOTP, recuperación y WebAuthn del mismo script y el ensayo de `verify/replacement/replacement.sh 10.147.110.0/24`. La referencia leyó el evento `890c57ffe27347a98eee5b2600e5fddd` de sentry-go 0.50.0 con fixture `12d730d20c69e7952e8522f85f04bca38bc0d233`. Misma base, URL y DSN, con huella de esquema e historial `6e1a590ef25579dc80b52b1bd9bf86d7e1004d83871549a133e0a039a3fe8694` sin DDL adicional. Por espacio, los ensayos locales montaron el binario `6748f3a2e536de6333300a73a808a34c376442ab9d6e9bacfe1fbeb45881376d` en solo lectura en la imagen `sha256:2f2886ac534fd2065e5649a32ee2aabb11f80256a4ed3a148b3c5c8c9ec16f78`. CI construye la imagen habitual. La prueba interactiva con dos membresías se ejecutó localmente.
