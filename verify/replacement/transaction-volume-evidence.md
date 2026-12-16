# Series de transacciones por proyecto · #491

**Documentado.** La [API de estadísticas](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/stats/api.py) y el [contrato de filtros](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/stats/schema.py) exponen `GET /api/0/organizations/{organization}/stats_v2/`. La comprobación usa la categoría `transaction` y el proyecto performance-check. Complementa la [serie de errores](project-hourly-evidence.md).

**Observado el 16 de diciembre de 2026 UTC.** GlitchTip 7.0.0, imagen `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`. Con sentry-go 0.50.0 y el [emisor de tareas](../reference/fixture/transaction/main.go) en el blob `7a10fd9b56ced74a151c1e64b5cf97c80010c549`, dos ejecuciones de checkout y una de inventory sumaron tres transacciones. Se comprobaron los grupos por la API de rendimiento y las cantidades por la API de estadísticas. La serie de errores del mismo proyecto permaneció vacía.

**Verificado.** La candidata anterior `0521a495` rechazó con 422 el rango de 42 días menos un segundo con intervalo horario. Ahora se valida la duración original en días completos antes de redondear los extremos. El [cliente autenticado](transaction-groups.py) verificó las respuestas en ambos relevos. Al acortar cada límite un segundo, los dos servidores devolvieron 200. En el límite exacto devolvieron 422.

| Intervalo | Límite rechazado | Puntos observados justo por debajo |
| --- | ---: | ---: |
| 1m | 1 día | 1.501 |
| 1h | 42 días | 1.010 |
| 1d | 1.001 días | 1.002 |

Los puntos dependen de la alineación de las horas. Un punto de la serie por minuto abarca una ventana de una hora. Las ventanas se solapan. Para contar ejecuciones se usó la serie horaria.

| Escritor | Total recibido al entrar | Total tras enviar tres tareas |
| --- | ---: | ---: |
| Referencia | 0 | 3 |
| GoodSentry | 3 | 6 |
| Referencia al volver | 6 | 9 |

El token con `org:read` obtuvo las mismas cantidades horarias con `sum(quantity)` y `sum(times_seen)`. Sin autenticación se recibió 401, solo con `project:read` se recibió 403 y con el token de una cuenta ajena o un proyecto inexistente se recibió 404. La comprobación usó una sola PostgreSQL 18.7, la misma URL y DSN y un único escritor. El esquema e historial conservaron la huella `ee0365330be87997d349c3eb545bfd6fd18bfa34fa4f8b22425b8af415d3b521` sin DDL adicional.

**Diferencia conocida.** Al combinar una fecha inicial sin hora y un final con zona horaria, v7 respondió 500 en una observación exploratoria. GoodSentry rechaza la fecha incompleta con 422. Quedan fuera de esta comprobación la igualdad de los mensajes de validación y las series con varios proyectos activos a la vez.

**Reproducción.** Ejecutar `VERIFY_TRANSACTION_VOLUME=1 bash verify/replacement/transaction-groups.sh 10.147.110.0/24` con Docker, Go y Python 3. La subred privada debe estar libre. El parámetro activa las comprobaciones del cliente de prueba. La aplicación usa el arranque habitual.

**Regresión.** Pasaron `go test ./...`, `go vet ./...`, el recorrido de Chromium de la gráfica de errores y `bash verify/replacement/replacement.sh 10.147.110.0/24`. La referencia recuperó el evento `261e862c649a4025ac5e285447564d71` del emisor Go 0.50.0, fixture `12d730d20c69e7952e8522f85f04bca38bc0d233`, con PostgreSQL, URL y DSN intactos. Huella de esquema e historial del ensayo completo `249952334f108281863fd66aede73525cfd84690f69af776d950a88877100c71`. Por espacio, los ensayos locales montaron el binario `a3d90c3b3de3d18e83d662af5fc882d94b96702fd78364737f6dd21236f8019c` en solo lectura en la imagen `sha256:2f2886ac534fd2065e5649a32ee2aabb11f80256a4ed3a148b3c5c8c9ec16f78`. CI construye la imagen habitual y comprueba los dos lados del límite horario. El ensayo con nueve transacciones y los tres límites se ejecutó localmente.
