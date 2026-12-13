# Detect missed heartbeats and recover on a new check-in

A heartbeat monitor records missed checks. Its displayed state changes to
down once the configured consecutive failures are reached. A successful
check-in at the original URL recovers the monitor and starts a new transition
time.

## Reference and replacement evidence

- [Pinned GlitchTip v7](../reference/v7-evidence.md) ran its scheduled worker
  against a local monitor with an eight-second interval and a two-failure
  threshold. The first failed check appeared in the history while the
  monitor remained up. The second changed the displayed state to down. A
  separate monitor received no check-in and recorded its first miss.
- [The public-interface fixture](heartbeat-overdue.py) uses the original
  database and URL for both services. GoodSentry sees the historical down
  state, recovers on a new ping, then records the next two missed checks.
  It also records a miss for a new monitor that never checked in.
  Restored GlitchTip reads those checks and recovers on the original URL.
- [The replacement runner](replacement.sh) uses one writer at a time on the
  same PostgreSQL instance, public origin, and original SDK DSN.

GoodSentry checks heartbeat intervals in the background when uptime is enabled.
It retains the raw missed checks and records the status and hourly totals on
the existing v7 tables. Notification delivery, active probes, and status pages
have separate coverage work under the spec.

The previous GoodSentry revision 7f8c7b3ca8a91682a75fec764ee156267f567164 recorded a recovery ping and never
scheduled the next missed checks. The focused passing image was sha256:c7a02dc0ed141472a7531c2f4a66b619fce5470a549f8ecb000a1a5940309365.
Native public smoke passed.

## Lectura del historial durante la transición

El 13 de diciembre de 2026 el [job de f9fb33cf](https://github.com/jerolan/good-sentry/actions/runs/49145897043/job/151181352107) falló en la fase de la referencia. La aserción combinaba la conservación del primer fallo y el estado del monitor. El registro no permite atribuirlo a una condición específica.

En la versión fijada, el [trabajo de monitorización](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/uptime/tasks.py#L140) registra los fallos y actualiza el estado por separado. El [detalle](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/uptime/api.py#L367) lee primero el estado y después los controles. La [prueba en memoria](test_heartbeat_observation.py) reprodujo la aserción con una lectura intermedia.

Ejecutar `python3 -B verify/replacement/test_heartbeat_observation.py`. Pasaron cuatro pruebas. Solo para la referencia, si se ven exactamente dos fallos y el estado y la fecha siguen siendo los iniciales, se admite una lectura adicional a los 220 ms dentro del plazo original. Los dos controles deben seguir idénticos y el estado debe marcar la caída con la fecha del segundo. Se rechazan el historial modificado, el estado que sigue sin actualizarse y una transición parcial en GoodSentry.
