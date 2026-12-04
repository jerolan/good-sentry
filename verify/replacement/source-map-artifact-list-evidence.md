# #19 · Artefactos de release para source maps

La prueba local usó GlitchTip v7.0.0 con el digest fijado en [compose.yaml](../reference/compose.yaml), el CLI oficial [Sentry CLI 2.58.2](https://github.com/getsentry/sentry-cli/releases/tag/2.58.2), esbuild 0.25.11 y el SDK oficial [Sentry Browser 11.7.0](https://browser.sentry-cdn.com/11.7.0/bundle.min.js). GlitchTip, GoodSentry y el regreso a GlitchTip usaron la misma PostgreSQL, la misma URL y la DSN original del proyecto. Se detuvo cada aplicación antes de iniciar la otra.

| Operación | Resultado |
| --- | --- |
| `sentry-cli releases files source-map-legacy upload dist/app.min.js.map '~/app.min.js.map'` | GlitchTip devolvió HTTP 405 para la carga individual de este cliente. |
| `sentry-cli sourcemaps inject dist` y `sentry-cli sourcemaps upload --release source-map-bundle dist` | GlitchTip aceptó y procesó el artifact bundle con el script, el mapa y el Debug ID. Un segundo bundle agregó un script y mapa distintos a la misma release. |
| `sentry-cli releases files source-map-bundle list` | Ambos servicios listaron `extra.min.js → extra.min.js.map` y `app.min.js → app.min.js.map`. Coincidieron el ID, nombre, SHA1, fecha, tamaño y metadatos en las rutas de organización y proyecto. Los cursores de una aplicación funcionaron en la otra. Una release inexistente y el proyecto de control devolvieron una lista vacía. Sin token, ambas devolvieron 401. |
| Error nuevo en Chromium con el SDK oficial | GlitchTip devolvió `sourceMapFailure` en `../src/original.ts:4:9` para `b5a5334381914f48bc4d87bc390aed2f`. GoodSentry devolvió `e` en `app.min.js:3` para `99f0299d08fd4eee997d379747744215`. Tras el regreso, GlitchTip leyó las dos ocurrencias con sus ubicaciones almacenadas. |

## Repetir el listado local

1. Use una organización, un proyecto de prueba `synthetic-backend`, un proyecto de control `control` y un token de la cuenta de la fixture con `project:releases`. Mantenga el token y la DSN en un archivo privado con las claves `org`, `token` y `dsn`.
2. Compile dos módulos de prueba distintos con `esbuild --bundle --minify --sourcemap` a `app.min.js` y `extra.min.js`. Con el CLI 2.58.2, ejecute `sourcemaps inject` y `sourcemaps upload --release source-map-bundle` en cada directorio de salida, en ese orden. Use el origen local y el proyecto de la fixture. Espere a que el CLI liste los dos scripts.
3. Ejecute [source-map-artifact-list.py](source-map-artifact-list.py) como `python3 -B verify/replacement/source-map-artifact-list.py FASE ORIGEN_LOCAL CLI ESTADO_PRIVADO DIRECTORIO_EVIDENCIA`. En la primera ejecución use `reference`, después `candidate` y al volver a GlitchTip use `return`. El verificador compara las filas y continúa los cursores entre aplicaciones. Mantenga el directorio de evidencia fuera del repositorio.

GoodSentry ya permite consultar los artefactos registrados en la base compartida por el CLI. Quedan la carga y el ensamblado de artifact bundles en GoodSentry, la resolución de ubicaciones originales para eventos nuevos y el piloto autenticado. [#19](https://github.com/jerolan/good-sentry/issues/19)
