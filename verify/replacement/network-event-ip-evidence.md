# IP de red en las ocurrencias por envelope y store

**Documentado.** La [configuración de autenticación](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/event_ingest/authentication.py#L44) combina la anonimización de organización y proyecto. La [ingesta](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/event_ingest/api.py#L34) toma la dirección pública de red. El [cliente Python](../fixtures/ingest_wire.py) envió mensajes a loopback y usó las IP de ejemplo únicamente como datos del proxy. La muestra IPv4 incluyó un usuario con ID y dirección declarada diferente. La muestra IPv6 omitió el usuario.

**Referencia observada el 15 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió cuatro eventos por proyecto. El detalle de proyecto y la exportación JSON autenticada por incidencia coincidieron en ambos transportes.

| Organización | Proyecto | IPv4 | IPv6 |
| --- | --- | --- | --- |
| Activa | Activo | /24 | /64 |
| Activa | Inactivo | /24 | /64 |
| Inactiva | Activo | /24 | /64 |
| Inactiva | Inactivo | Completa | Completa |

**Candidata verificada el mismo día.** En `e73cc412` el evento nuevo conservó la dirección declarada `192.0.2.42` donde correspondía `93.184.216.0`. Con #445, GoodSentry leyó los 16 eventos originales y generó otros 16. La referencia leyó los 32 al volver. El [ensayo](check.py) comprobó el valor exacto en las 80 lecturas, incluido el ID de usuario cuando se había enviado. Ejemplos en `network-on-off` por envelope IPv4 son `a5b0502bb6f64a2b8cdd37a3480a7a59` y `551b7fc420d0474a94516dd5229bd35a`. La misma base PostgreSQL 18.7, URL y DSN por proyecto se conservaron con un escritor por turno.

Ejecutar `go test ./...`, `go vet ./...` y `bash verify/replacement/replacement.sh`. Por espacio, localmente se usó la subred `10.147.110.0/24`, PostgreSQL y temporales en memoria e imagen base local `sha256:2f2886ac534fd2065e5649a32ee2aabb11f80256a4ed3a148b3c5c8c9ec16f78` con el nuevo ejecutable en solo lectura. Se comprobó su SHA-256 `f0bd88e86fab0e1e1afb95155160d792174d6d36d41484d2b28afef7a9459331` dentro del contenedor. CI construye desde el Dockerfile del repositorio.

Las [pruebas unitarias](../../internal/portal/event_ip_test.go) cubren conexiones directas, redes privadas y los proxies configurados. El ensayo de relevo cubre un proxy local de confianza. Quedan fuera la red del piloto, los informes CSP y los demás tipos de telemetría.
