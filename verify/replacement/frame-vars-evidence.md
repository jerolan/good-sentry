# Variables locales en excepciones de Python

**Documentado.** El [contrato del frame](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/shared/schema/exception.py#L68) admite variables de texto, listas y objetos. El límite de 16 384 se aplica a cada valor. La [política de evento](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/event_ingest/pii_scrubber.py#L120) incluye las excepciones. En `831977d3` el JSON del evento nuevo `3700c84fabf541b4827e4623dd842b32` omitió las variables.

**Referencia observada el 15 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió excepciones sintéticas por store con el [cliente Python](../fixtures/legacy_store.py). Los cuatro proyectos conservaron el paso de compra y los tipos de los elementos de la lista. Una cadena de 16 385 caracteres pasó a `[Truncated: 16385 bytes]` sin afectar a las demás variables.

| Proyecto | Valores observados |
| --- | --- |
| tag-default | El correo de la lista y el valor de `authToken` se ocultaron con `[Filtered]`. |
| tag-opt-out y tag-empty-policy | Se conservaron los valores ficticios originales salvo el truncamiento. |
| tag-override | La política propia ocultó `tenant_code` con `[Hidden]`. |

**Candidata verificada el mismo día.** El [ensayo](check.py) comparó `vars` completo en los detalles por proyecto e incidencia y en el JSON autenticado. La referencia leyó cuatro eventos, GoodSentry leyó los cuatro anteriores y cuatro nuevos, y la referencia recuperó los ocho tras la vuelta, incluidos `2592412c1e634fb98ac6892c80366da0` y `48046c7743714cb0a470b2a32279bb67`. Se mantuvieron PostgreSQL 18.7, URL y DSN por proyecto con un escritor por turno.

Ejecutar `go test ./...`, `go vet ./...` y `bash verify/replacement/replacement.sh`. El ensayo local usó la subred `10.147.110.0/24`, temporales y PostgreSQL en memoria e imagen local `sha256:2f2886ac534fd2065e5649a32ee2aabb11f80256a4ed3a148b3c5c8c9ec16f78` con el nuevo ejecutable en solo lectura. Su SHA-256 dentro del contenedor fue `4d426590af1ead0bfdbfc3804693c54b24d354593fa907e83ea149579960b9f8`. CI construye desde el Dockerfile. Las [pruebas unitarias](../../internal/portal/frame_variables_test.go) cubren también el límite con Unicode y listas y la omisión de variables con política inválida. La verificación externa se limita a los casos por store descritos.
