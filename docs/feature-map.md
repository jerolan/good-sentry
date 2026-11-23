# Mapa funcional de referencia: GlitchTip

Este mapa ayuda a elegir incrementos de GoodSentry. El [spec #3] fija el alcance: el primer incremento no espera a que el inventario sea exhaustivo ni a que exista paridad. El glosario define términos; no registra prestaciones ni resultados.

## Referencia y estados de evidencia

- **Referencia fijada:** GlitchTip [v6.2.6], tag del backend en `d3039088e913a591a8e6544a2d2fffc865a9711a`. El tag identifica la versión, no el build que se ejecutó. [#5] usa el [Compose oficial] con PostgreSQL desechable y registra el artefacto exacto.
- **Documentado:** las [guías de GlitchTip] consultadas el 22 de noviembre de 2026 evolucionan con el producto. Las [notas de 7.0], por ejemplo, anuncian alertas por entorno, un destinatario Slack y cambios de permisos y simbolicación. No atribuir esas novedades a v6.2.6. Las notas de [6.1] y [6.2] ayudan a ubicar funciones en el tiempo; tampoco acreditan una ejecución en v6.2.6.
- **Observado en la referencia:** solo si una corrida identificada en GlitchTip muestra el resultado esperado. El flujo de errores de servidor tiene una [observación histórica][evidencia #5] y una [comparación DSN-only][evidencia #6].
- **Histórico:** la [investigación de octubre] registra fuentes y el tag, no un resultado de ejecución en GlitchTip. La [guía del GoodSentry anterior] registra comprobaciones de la implementación anterior, entre ellas SDKs, triaje y receptores locales. Sirven para elegir qué probar, no como evidencia de GlitchTip ni del reinicio.
- **Verificado en la candidata:** solo después de ejecutar el flujo sobre una imagen identificada de GoodSentry y observar el resultado. Los flujos del [#6] y el [#8] tienen evidencia local de la candidata. [Comparación DSN-only][evidencia #6] · [Recibo y fallo de webhook][evidencia #8].

## Alcance comprometido

| Flujo | Comportamiento documentado en GlitchTip | Resultado en GoodSentry |
| --- | --- | --- |
| Primer incremento: investigar un error de backend ([#6]) | [Inicio] y [Errores]: crear o elegir un proyecto, obtener su DSN, enviar un error con el SDK y abrir el issue. | Crear o elegir el proyecto y obtener su DSN. Enviar la misma excepción sintética desde un backend de prueba con el SDK oficial, fuera de producción, cambiando solo el DSN y manteniendo SDK, código y el resto de la configuración. En la referencia y la candidata, abrir el issue y su ocurrencia en el proyecto esperado y leer mensaje y stack. Con dos proyectos y eventos distinguibles, cada evento aparece en el suyo y no en el otro. Un HTTP exitoso no basta. [Verificado localmente][evidencia #6]. |
| Piloto posterior ([#7]) | Los [proyectos][Inicio] reciben errores por separado. No es un flujo de paridad de despliegue. | Usar la imagen verificada en un portal Railway con dos backends personales, cada uno con su proyecto y DSN. Integrar el SDK oficial donde falte. Verificar el aislamiento fuera de producción; en producción, observar solo errores naturales. No configurar alertas ni webhooks en el piloto. |
| Siguiente incremento, independiente: alerta por webhook ([#8]) | [Errores] describe reglas de frecuencia y un destinatario webhook. No especifica aquí un contrato de payload. | Un receptor controlado procesa la notificación y conserva un recibo asociado al issue o evento. En otra prueba, provocar un fallo de entrega y comprobar que el error sigue guardado y se pueden leer mensaje y stack. No depende del piloto ni promete reutilizar receptores existentes. [Verificado localmente][evidencia #8]. |

La entrega inicial conserva la apariencia de GoodSentry. CI migra y arranca con la misma imagen Go y PostgreSQL externo, sin worker separado obligatorio. En Railway, se ejecuta la migración de esa imagen antes del arranque. Son decisiones de GoodSentry, no comportamientos que deba copiar de GlitchTip.

## Candidatos no comprometidos

Estas pistas se evalúan por separado. Las fuentes describen resultados que vale la pena contrastar, no verificaciones en v6.2.6 ni requisitos de entrega.

| Familia | Flujo a evaluar y fuente |
| --- | --- |
| Disponibilidad | Configurar un chequeo HTTP o heartbeat y observar caída y recuperación; evaluar historial o página de estado por separado. [Uptime], [notas de 7.0]. |
| Rendimiento | Enviar transacciones y spans, localizar una operación lenta y abrir su desglose. [Rendimiento], [6.2]. |
| Logs | Enviar, filtrar y seguir un log hasta su traza. Probar aparte el exportador OTLP directo: la [guía de logs] y el [anuncio de 6.2][6.2] no coinciden sobre ese transporte. |
| Triaje | Agrupar, buscar y filtrar issues; asignar, comentar o resolver un issue. [Errores], [CLI beta], [6.2]. |
| Frontend y stacks | Capturar un error del navegador, subir source maps y leer la ubicación original; registrar reportes CSP como flujo separado. [Errores], [CSP]. |
| Diagnóstico nativo | Enviar un minidump y leer el stack con símbolos de una compilación identificada. [6.1], [CLI beta]. No inferir formatos admitidos en v6.2.6 a partir de las [notas de 7.0]. |
| Releases y deploys | Registrar una versión, un deploy o los commits asociados y consultarlos con un cliente identificado. [CLI beta]. |
| Identidad y administración | Gestionar organizaciones, equipos, accesos, claves de proyecto y proveedores de inicio de sesión. [Inicio], [Instalación], [notas de 7.0]. |
| Automatización e integraciones | Consultar datos permitidos mediante API, CLI o MCP, o abrir datos en GitLab o Grafana. [API], [CLI beta], [MCP], [Integraciones]. Evaluar cada cliente y versión de SDK adicionales por flujo. |
| Canales adicionales de alerta | Recibir email o mensajes en un proveedor específico y confirmar el recibo; el webhook genérico no los acredita. [Errores], [notas de 7.0]. |
| Operación de datos | Medir qué datos se retienen y comprobar que un conjunto archivado se puede consultar. [Instalación], [6.1]. La migración de datos históricos no forma parte del reinicio inicial. |
| Feedback y adjuntos | El [GoodSentry anterior][guía del GoodSentry anterior] documenta estos flujos. Quedan como pistas históricas: esta entrada no establece qué admite GlitchTip v6.2.6. |

## Cómo registrar una comprobación

Para cada flujo elegido, registrar fecha, artefacto de GlitchTip, imagen candidata si existe, SDK y versión, revisión del backend de prueba, resultado esperado y observado, y enlace a la evidencia. Registrar por separado el resultado de cada sistema, incluido si no se reprodujo. Una prueba histórica no sustituye la verificación de la candidata. Un resultado positivo no amplía el alcance comprometido.

[spec #3]: https://github.com/jerolan/good-sentry/issues/3
[#5]: https://github.com/jerolan/good-sentry/issues/5
[#6]: https://github.com/jerolan/good-sentry/issues/6
[#7]: https://github.com/jerolan/good-sentry/issues/7
[#8]: https://github.com/jerolan/good-sentry/issues/8
[v6.2.6]: https://gitlab.com/glitchtip/glitchtip-backend/-/tags/v6.2.6
[Compose oficial]: https://glitchtip.com/documentation/install/#docker-compose
[guías de GlitchTip]: https://glitchtip.com/documentation/
[6.1]: https://glitchtip.com/blog/2026-03-23-glitchtip-6-1-released/
[6.2]: https://glitchtip.com/blog/2026-06-22-glitchtip-6-2-released/
[notas de 7.0]: https://glitchtip.com/blog/2026-11-09-glitchtip-7-0-release/
[investigación de octubre]: https://github.com/jerolan/good-sentry/blob/7b9d7796bff343deebfcf5c58a6cc66d426f039a/tasks/wayfinder/research/glitchtip-baseline.md
[guía del GoodSentry anterior]: https://github.com/jerolan/good-sentry/blob/4deff897ba95c6900175d5bcc4aef3905bbc6964/docs/compatibility.md
[Inicio]: https://glitchtip.com/documentation/getting-started/
[Errores]: https://glitchtip.com/documentation/error-tracking/
[Rendimiento]: https://glitchtip.com/documentation/performance/
[Uptime]: https://glitchtip.com/documentation/uptime-monitoring/
[guía de logs]: https://glitchtip.com/documentation/logs/
[CLI beta]: https://glitchtip.com/documentation/cli/
[CSP]: https://glitchtip.com/blog/2022-05-26-csp/
[Instalación]: https://glitchtip.com/documentation/install/
[API]: https://app.glitchtip.com/api/docs
[MCP]: https://glitchtip.com/documentation/mcp/
[Integraciones]: https://glitchtip.com/documentation/integrations/

[evidencia #5]: ../verify/reference/evidence.md
[evidencia #6]: ../verify/candidate/evidence.md
[evidencia #8]: ../verify/webhook/evidence.md
