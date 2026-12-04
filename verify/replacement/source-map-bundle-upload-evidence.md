# #19 · Cargar un artifact bundle con Debug ID en GoodSentry

**Documentado.** [GlitchTip v7.0.0 anuncia los chunks](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/files/api.py) y [recibe el ensamblado del artifact bundle](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/sourcecode/api.py). [Sentry CLI 2.58.2](https://github.com/getsentry/sentry-cli/blob/2.58.2/src/utils/file_upload.rs) usa la capacidad `release_files` para seleccionar la carga por chunks y `artifact_bundles` para elegir el endpoint de ensamblado. La [prueba anterior](source-map-artifact-list-evidence.md) documenta HTTP 405 en la carga individual heredada de GlitchTip.

**Referencia observada.** El 4 de diciembre de 2026, GlitchTip v7.0.0, digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`, recibió el bundle de referencia del CLI oficial 2.58.2 y resolvió el error `6763ec38449a42e79b366966c459f65c` de Chromium y Sentry Browser 11.7.0 a `../src/original.ts:4:9`. El ZIP benigno producido por el CLI contenía `manifest.json`, el script minificado y su mapa con el mismo Debug ID.

**Candidato verificado.** El CLI oficial 2.58.2 subió un bundle nuevo a GoodSentry y confirmó el ensamblado para `source-map-candidate-upload`. El script `app.min.js` y el mapa `app.min.js.map` quedaron asociados al Debug ID `60105ee5-6823-536e-964d-c0fe688b83f9`. El segundo envío conservó el ID del artefacto `2` y SHA1 `4b906e3e69a5c981174b8cb4d0bcad41864a6a3b`. El catálogo mantuvo los datos después de reiniciar GoodSentry y al regresar a GlitchTip. El proyecto de control devolvió un catálogo vacío y la consulta sin token devolvió 401. Imagen local `sha256:e0dc64f4ce820840aa8a3035422e529875eb20f1ee8f56ae57cbb26ed590485b`. Pasó `go test -mod=readonly ./...`.

Se verificó el detalle autenticado de dos eventos nuevos contra el bundle cargado por GoodSentry con la DSN original. Ambos resolvieron `../src/original.ts:4:9` y conservaron el frame generado `app.min.js:3:59`.

| Aplicación que recibió el evento | ID del evento | Aplicación de lectura |
| --- | --- | --- |
| GoodSentry | `617540e3ea1648d8a06c0bbdd791ab3c` | GoodSentry y GlitchTip |
| GlitchTip, después del regreso | `9a5ba2593cc046b896171178dfa79008` | GlitchTip |

La prueba conservó el mismo contenedor de PostgreSQL 18.7, volumen de blobs, URL, cuenta y DSN. Se detuvo cada servicio antes de arrancar el otro. No se copiaron filas ni blobs entre servicios. El artefacto se produjo con esbuild 0.25.11 y el CLI oficial.

## Operación y repetición local

1. Use `GOODSENTRY_STORAGE=glitchtip-v7`, configure `GOODSENTRY_SOURCE_MAP_BLOBS_DIR` con el directorio `uploads/file_blobs` existente y dele permiso de escritura al servicio si será el escritor. Active `GOODSENTRY_ENABLE_SOURCE_MAP_UPLOADS=true`. Conserve el mismo volumen y la misma ruta lógica de GlitchTip. Mantenga un escritor durante el reemplazo. La API de carga requiere habilitación explícita.
2. Use la [fixture de resolución](source-map-event-evidence.md) con el mensaje `other browser source map` para el bundle de GoodSentry. Prepare `browser/dist/app.min.js` y el mapa, e inyecte sus Debug IDs con `sentry-cli sourcemaps inject`. Use una release y un proyecto, un token autorizado y el origen local. El directorio de trabajo debe contener `sdk.json` privado con la organización, token y DSN originales.
3. Sobre GoodSentry, ejecute `python3 -B verify/replacement/source-map-bundle-upload.py upload TRABAJO ORIGEN_LOCAL CLI`. El verificador invoca `sourcemaps upload --release source-map-candidate-upload` dos veces y verifica la identidad del artefacto y el listado oficial.
4. Ejecute [source-map-event.py](source-map-event.py) como en la fixture de resolución, usando `--release source-map-candidate-upload --message "other browser source map"`. Confirme el archivo, línea, columna y frame generado. Ejecute el verificador de carga con `readback` tras reiniciar GoodSentry y tras volver a GlitchTip. Capture otro evento en GlitchTip y lea el ID guardado de GoodSentry.

El alcance verificado admite bundles ZIP de JavaScript con pares de script minificado y mapa por Debug ID, una release, un proyecto y un chunk de hasta 8 MiB. Sigue pendiente el piloto autenticado de [#19](https://github.com/jerolan/good-sentry/issues/19). El transporte de varios chunks y otros tipos de artefacto quedan fuera de lo verificado.
