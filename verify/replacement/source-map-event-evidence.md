# #19 · Resolver un error nuevo con un mapa existente

**Documentado.** La [referencia GlitchTip](https://glitchtip.com/documentation/cli/) permite asociar mapas con Debug IDs. El paso anterior observó que Sentry CLI 2.58.2 acepta `sourcemaps upload` con un artifact bundle en GlitchTip v7.0.0 y recibe 405 en la carga individual heredada. [Prueba de carga y catálogo](source-map-artifact-list-evidence.md)

**Referencia observada.** El 4 de diciembre de 2026 se subió `app.min.js` con su mapa y Debug ID `8fd59216-cda3-5c37-abfe-a087b0777904` usando [Sentry CLI 2.58.2](https://github.com/getsentry/sentry-cli/releases/tag/2.58.2) y la release `source-map-bundle`. Chromium y Sentry Browser 11.7.0 capturaron el error `300cf52284c54b4bacca042370e5ec1b`. GlitchTip v7.0.0, digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`, devolvió `../src/original.ts:4:9` y retuvo el frame generado `app.min.js:3:59`.

**Candidato verificado.** Con la misma PostgreSQL 18.7, URL y DSN, y con un solo servicio activo a la vez, GoodSentry capturó `a966c8bafecf4808869444058c8336c1` en Chromium. El detalle autenticado del proyecto mostró `../src/original.ts:4:9`, el frame generado `app.min.js:3:59` y el nombre de función minificado `e`. Consultar el evento por el proyecto de control devolvió 404. Tras detener GoodSentry y arrancar GlitchTip, la referencia leyó ambas ocurrencias con sus ubicaciones originales. Imagen candidata local `sha256:4b713a5019fb86bcc8567371047deace544d82d7b94f4927eed8d2594a47754d`. `go test -mod=readonly ./...` pasó.

## Operación y repetición local

Use `GOODSENTRY_STORAGE=glitchtip-v7` con la base compartida y monte para lectura el directorio `uploads/file_blobs` que ya contiene los artefactos de GlitchTip. Configure `GOODSENTRY_SOURCE_MAP_BLOBS_DIR` con la ruta montada para ese directorio. La ruta queda desactivada si no se configura. GoodSentry busca el Debug ID en la organización del proyecto, limita el trabajo por evento y usa el frame generado si el mapa no está disponible. Las ubicaciones de archivos se muestran a partir del mapa local.

1. Use la organización y el estado privado de la [prueba de catálogo](source-map-artifact-list-evidence.md). Dentro del directorio de trabajo, cree `browser/src/original.ts` con lo siguiente.

   ```typescript
   function sourceMapFailure(): never {
     const marker = "local browser source map";

     throw new Error(marker);
   }
   Object.assign(globalThis, { sourceMapFailure });
   ```

2. Desde `browser/`, ejecute `esbuild src/original.ts --bundle --minify --sourcemap --outfile=dist/app.min.js` con esbuild 0.25.11. Inyecte el Debug ID con `sentry-cli sourcemaps inject dist` y suba el bundle en GlitchTip con `sentry-cli sourcemaps upload --release source-map-bundle dist`.
3. Con Chromium disponible y `PYTHONPATH=verify/fixtures`, ejecute `python3 -B verify/replacement/source-map-event.py TRABAJO ORIGEN_LOCAL reference` y guarde su salida como `TRABAJO/browser-reference.log`. El script lee la DSN y el token de `TRABAJO/sdk.json`.
4. Detenga GlitchTip. Arranque GoodSentry con la misma base y el mismo origen. En la configuración de la prueba de reemplazo, el directorio ya montado es `/reference-uploads/file_blobs`. Repita el script con `candidate` y guarde la salida en `TRABAJO/browser-candidate.log`.
5. Detenga GoodSentry, arranque GlitchTip y repita con `return` para comprobar las dos ocurrencias y los frames de origen y generados.

Pendiente en [#19](https://github.com/jerolan/good-sentry/issues/19) la carga y persistencia del bundle en GoodSentry, así como el piloto autenticado. La implementación de este paso consulta mapas locales previamente subidos y conserva el nombre de función generado.
