# #19 · Artifact bundle de JavaScript en dos chunks

**Documentado.** [GlitchTip v7.0.0 anuncia chunks de 32 MiB](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/files/api.py). [Sentry CLI 2.58.2](https://github.com/getsentry/sentry-cli/blob/2.58.2/src/utils/file_upload.rs) divide el ZIP según el tamaño anunciado por el servidor y envía al ensamblador el SHA1 del archivo y los SHA1 de los chunks en orden.

**Referencia observada.** El 4 de diciembre de 2026, GlitchTip v7.0.0, digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`, recibió del CLI el bundle `source-map-bundle`, de 36 661 650 bytes. El almacenamiento registró chunks de 33 554 432 y 3 107 218 bytes. Chromium y Sentry Browser 11.7.0 capturaron `3a2b74657c4745669439268ab1072bb1`, que se resolvió a `../src/original.ts:4:9`. La carga heredada individual mantiene el resultado 405 documentado en la [prueba inicial](source-map-artifact-list-evidence.md).

**Candidato verificado.** La imagen local `sha256:474dab539730ef6da6124131b0e015ae205e6bc7ee68783d2b627a1ee833acba` anunció chunks de 4 MiB y mantuvo el límite anterior de 8 MiB por ZIP. El CLI subió `source-map-multichunk-upload`, de 6 111 252 bytes, en dos chunks. El registro `artifact bundle assembled chunks=2 archive_bytes=6111252` apareció tanto en la primera carga como en el reenvío. El catálogo conservó los archivos, asociaciones y fechas al reenviar, reiniciar GoodSentry y volver a GlitchTip. Pasó `go test -mod=readonly ./...`.

| Artefacto | ID | Debug ID |
| --- | --- | --- |
| `app.min.js` → `app.min.js.map` | `11` | `5b7a1a08-542d-5629-95a7-6853d8223cfb` |
| `companion-0.js` → `companion-0.js.map` | `10` | `3cbbc654-34bd-5261-a577-50497936fcf3` |

GoodSentry capturó `85bac168b5124bc4a657d2fbffb73e15`; GlitchTip leyó ese evento y capturó `a3d6ec203a0b4a36a377e5ae9f695797` al volver. Ambos mostraron `../src/original.ts:4:9` y conservaron el frame generado `app.min.js:3:59`. El proyecto de control carecía de artefactos de esa release y la consulta sin token devolvió 401. Se conservaron el mismo contenedor de PostgreSQL 18.7, el mismo volumen de blobs, la URL, la cuenta y la DSN original. Cada aplicación se detuvo antes de iniciar la otra.

## Repetir la prueba local

1. Use la [configuración compartida y el token de la fixture](source-map-bundle-upload-evidence.md). Ejecute `python3 -B verify/replacement/source-map-multichunk-fixture.py TRABAJO reference ESBUILD CLI` con esbuild 0.25.11 y Sentry CLI 2.58.2. Suba `TRABAJO/browser/dist` con `sentry-cli sourcemaps upload --release source-map-bundle` a GlitchTip. Capture un evento con la [fixture de resolución](source-map-event.py).
2. Genere la variante `candidate` en otro directorio de trabajo con la misma cuenta y DSN. Detenga GlitchTip y arranque GoodSentry con los uploads habilitados y el volumen de blobs existente. Ejecute `python3 -B verify/replacement/source-map-bundle-upload.py upload TRABAJO ORIGEN_LOCAL CLI --release source-map-multichunk-upload --asset companion-0.js`. Compruebe `chunks=2` en los registros del servicio.
3. Capture un evento con `source-map-event.py` y las opciones `--release source-map-multichunk-upload --message "fresh browser source map"`. Guarde el resultado de la fase `candidate` como `TRABAJO/browser-candidate.log`. Repita el verificador de carga con `readback` después de reiniciar GoodSentry y después de volver a GlitchTip con el mismo volumen.
4. En GlitchTip, capture otro evento con las mismas opciones y fase `reference`. Guarde el resultado como `TRABAJO/browser-reference.log`. Ejecute la fase `return` para leer las dos ocurrencias.

La compatibilidad verificada en GoodSentry llega a dos chunks y 8 MiB por ZIP. El ejemplo mayor de GlitchTip establece el comportamiento de referencia. El piloto autenticado de [#19](https://github.com/jerolan/good-sentry/issues/19) sigue pendiente.
