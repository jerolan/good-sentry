# Piloto de GoodSentry en Railway

Este checklist documenta el piloto histórico del [#7]. Para el reemplazo en sitio, rige la [spec #9](https://github.com/jerolan/good-sentry/issues/9). Completarlo requiere autorización para el piloto y la evidencia de compatibilidad del [#6]. El piloto usa dos backends personales y un portal con dos proyectos.

La [fase 1 local](../verify/pilot/evidence.md) verificó DietApp y Guía Redactado con sus servidores reales. Railway solo ofrecía entornos de producción. El orden de un rollout posterior autorizado es DietApp y después Guía Redactado.

## Antes de habilitar el piloto

- [ ] Confirmar una comparación local completa del #6 con GlitchTip v6.2.6. Registrar el commit, el identificador de la imagen candidata, la versión del SDK y los resultados de ambos sistemas.
- [ ] Elegir los dos backends y un entorno de prueba para cada uno. Anotar responsable, SDK y versión. Si algún backend carece de instrumentación, planear la integración con su SDK oficial y validarla fuera de producción.
- [ ] Identificar una imagen candidata por digest y el mecanismo autorizado para entregarla a Railway. Validar el artefacto para la plataforma de despliegue antes del arranque.

## Configuración prevista

- [ ] Crear un servicio nuevo para GoodSentry y un PostgreSQL dedicado, externo al contenedor de Go. Si comparten entorno en Railway, conectar por red privada. Configurar `DATABASE_URL` con la conexión de esa base.
- [ ] Configurar `PUBLIC_URL` con el origen HTTPS del portal y guardar `PORTAL_USER` y `PORTAL_PASSWORD` como variables del servicio. El binario lee `PORT` de Railway.
- [ ] Ejecutar `/goodsentry migrate` como comando de predespliegue de la misma imagen, en forma directa y sin shell. Un código de salida distinto de cero detiene el despliegue. Usar el arranque predeterminado de la imagen y configurar `/healthz` como comprobación de disponibilidad.
- [ ] Crear un proyecto por backend y asignar su DSN. Mantener ambos proyectos sin alertas ni webhooks.

## Comprobación y reversión

- [ ] En los entornos de prueba, enviar un evento sintético distinguible por backend. Abrir su issue y ocurrencia desde el proyecto correspondiente, comprobar mensaje y stack, y verificar que el evento no se puede abrir desde el otro proyecto.
- [ ] En producción, esperar eventos naturales. No provocar excepciones ni importar datos históricos. Registrar los resultados sin guardar contraseñas, DSN ni payloads de producción.
- [ ] Antes del cambio, identificar cómo restaurar la configuración previa del SDK de cada backend. Si falla la migración, conservar el despliegue activo. Si falla la nueva versión, evaluar la compatibilidad del esquema antes de volver a un artefacto anterior. La reversión de Railway restaura la imagen y sus variables. La base de datos requiere su propio plan de restauración.

[#6]: https://github.com/jerolan/good-sentry/issues/6
[#7]: https://github.com/jerolan/good-sentry/issues/7

Referencias de Railway

- [Comando de predespliegue](https://docs.railway.com/deployments/pre-deploy-command)
- [Comando de arranque de una imagen](https://docs.railway.com/deployments/start-command)
- [Comprobaciones de disponibilidad](https://docs.railway.com/deployments/healthchecks)
- [Red privada](https://docs.railway.com/networking/private-networking)
- [Reversión de despliegues](https://docs.railway.com/deployments/deployment-actions#rollback)
