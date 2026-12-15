# Avisos de caída y recuperación de un heartbeat · #456

**Documentado.** La referencia fija es GlitchTip 7.0.0 para linux/amd64, digest `sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`. Consultamos los contratos de [confirmación de caída](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/uptime/tasks.py#L268), [recuperación](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/uptime/api.py#L327) y [correo](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/uptime/email.py#L53).

**Referencia observada el 15 de diciembre de 2026 UTC.** El proyecto Packing tenía dos reglas de disponibilidad por correo para entornos distintos. El monitor 1, Orchard heartbeat, pertenecía a `orchard`, con intervalo de nueve segundos y umbral de dos fallos. Dos pulsos iniciales y el primer fallo no generaron aviso. El segundo fallo produjo un mensaje de caída. El siguiente fallo no lo duplicó. Dos pulsos posteriores produjeron una sola recuperación. El receptor SMTP local comprobó destinatario, asunto, estado, campo de hora y enlace al monitor sin exponer la ruta de envío de pulsos.

**Candidata verificada el mismo día.** En `ac04088b` el monitor cayó sin entregar el aviso. Con el cambio, el buzón pasó de dos a cuatro mensajes tras repetir el ciclo y permaneció en cuatro al volver a la referencia. El enlace de GoodSentry mostró Down y después Up, proyecto y entorno con sesión. Sin sesión respondió 401 y con una organización inexistente respondió 404. El enlace de preferencias abre `/profile/notifications`. La referencia enlaza a la configuración del proyecto.

Se alternaron los servicios sobre un único contenedor PostgreSQL 18.7 con la misma URL, DSN y ruta de pulsos. Cada fase leyó el evento `263708871a19470f853cf274b4f80eca` de sentry-go 0.50.0 y su entorno. Al volver, la API de historial conservó ambas caídas confirmadas y la recuperación de GoodSentry con sus instantes exactos. El esquema y el historial de migraciones conservaron la huella `4551845961efbf40b4702cc25f0632d08179a9c9879da1560a92fb878830175c` sin DDL adicional.

**Reproducción local.** Ejecutar por separado en una subred libre.

```sh
bash verify/replacement/project-alert-email.sh --heartbeat 10.147.110.0/24
bash verify/replacement/replacement.sh 10.147.110.0/24
```

Por espacio se compiló en memoria y se montó el ejecutable de solo lectura. SHA-256 del binario de la prueba SMTP con Go 1.27.4, `1d3d93159458ef1e31ed0ebaa8e43720a43c929dddf4bb8486b30eb7c70a15fd`. La prueba específica es local. CI ejecuta la regresión general con la construcción habitual.

**Límites.** La cola admite 256 cambios en memoria sin reintentos. Puede perder avisos al reiniciar, saturarse o fallar SMTP. Quedan pendientes los monitores activos y otros canales de #25. Durante la preparación, el listado de claves de Packing con sesión funcionó en la referencia y devolvió 401 en `ac04088b`. El ensayo usa el mismo token de lectura en los dos servicios para verificar el DSN.
