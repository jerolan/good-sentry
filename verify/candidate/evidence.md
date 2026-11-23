# Comparación DSN-only del flujo de errores

[Issue #6] · 22 de noviembre de 2026, hora de Ciudad de México · Linux amd64

- **Documentado.** El SDK envía una excepción al DSN del proyecto. En el destino, el operador abre el issue y la ocurrencia esperada y lee el mensaje y el stack. [Guía de GlitchTip] · [Protocolo de envelopes de Sentry]
- **Observado en la referencia.** GlitchTip v6.2.6, índice OCI `sha256:a3d8eb1b36c1e1603d55ab32711ea3dd8115874742a781a57391a62a16e0dff6`, manifiesto Linux amd64 `sha256:b88013c8e5327fc1d49bd432516746e2eedb9d3cf6dcf739ec9da24be65f74be`. PostgreSQL quedó saludable y `./manage.py migrate --check` pasó. La lectura autenticada de `/api/0/projects/goodsentry-reference/synthetic-backend/events/7a9bbd49ca984113955c876fc2ff4a49/` devolvió HTTP 200, el ID exacto, grupo `1`, mensaje `goodsentry reference: synthetic backend exception` y el frame `captureSyntheticException`.
- **Verificado en la candidata.** GoodSentry `c7baa72aca8b4a84ade759fa81fdefb7ab321af2`, índice OCI local `sha256:3b62eb3fb3d9c1a3799be40eae37dded5e59a0f8d419350ba05bc94c428e0052`, manifiesto Linux amd64 `sha256:1a5c818eb770c58afdca55ad830ca67a22f69d475344789948c61f677a3990c9`. La imagen ejecutó `migrate` dos veces y sirvió el portal antes y después de un reinicio. La navegación autenticada abrió cada ocurrencia en el proyecto esperado con el mismo mensaje y frame que la referencia. La aparición del evento se comprobó desde la lista de su proyecto y las rutas cruzadas devolvieron HTTP 404, antes y después del reinicio.

| Proyecto en GoodSentry | Ocurrencia autenticada |
| --- | --- |
| smoke one | `/projects/1/issues/1/events/9159dbd11d0d418f9da74c0f20e09335` |
| smoke two | `/projects/2/issues/2/events/d347712ffd2d491c9e813152a0e48c4b` |

Ambas instancias usaron PostgreSQL desechable de la imagen `postgres:18@sha256:74935e72241653ca55e0414067e6d8763aceb8a810eb51b452253ec3dcfc4336`. El mismo ejecutable se usó primero contra GlitchTip y después contra GoodSentry. El único cambio de configuración de la sonda fue `SENTRY_DSN`. El SDK oficial fue `github.com/getsentry/sentry-go` v0.50.0, el árbol Git de la sonda fue `b312fa27103bd845bcdf6325c9800e87e4e270b3` y el SHA-256 del ejecutable construido con Go 1.27.2 fue `4f345d9458927191142648cc516610e7270902042ab72f1290ca6c509d7cc0ff`.

## Reproducción local

1. Compilar una sola vez desde `verify/reference/fixture` con `GOWORK=off go build -mod=readonly -trimpath -o "$FIXTURE" .` y registrar `sha256sum "$FIXTURE"`.
2. Arrancar GlitchTip con `bash verify/reference/reference.sh start [SUBRED_LIBRE]`. Seguir el [procedimiento de referencia] para crear un proyecto con datos sintéticos, ejecutar `SENTRY_DSN="$REFERENCE_DSN" "$FIXTURE"` y comprobar el evento en su proyecto mediante la interfaz autenticada.
3. Ejecutar `SMOKE_SUBNET="$SUBRED_LIBRE" bash verify/candidate/smoke.sh "$FIXTURE"`. El script crea dos proyectos sintéticos, cambia el DSN para cada envío, abre cada ocurrencia y repite las comprobaciones después del reinicio. `SMOKE_SUBNET` solo hace falta si Docker no puede asignar una subred.
4. Detener el Compose de GlitchTip con `bash verify/reference/reference.sh stop "$RUN_DIR"`. El script de GoodSentry limpia sus propios recursos. El flujo de CI invoca el mismo script de GoodSentry. La evidencia anterior proviene de la ejecución local.

[Issue #6]: https://github.com/jerolan/good-sentry/issues/6
[Guía de GlitchTip]: https://glitchtip.com/documentation/error-tracking/
[Protocolo de envelopes de Sentry]: https://develop.sentry.dev/sdk/foundations/envelopes/
[procedimiento de referencia]: ../reference/README.md
