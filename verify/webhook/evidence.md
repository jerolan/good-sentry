# Verificación local del webhook

[Issue #8] · 22 de noviembre de 2026, hora de Ciudad de México · Linux amd64

GoodSentry intentó entregar una notificación JSON por ocurrencia nueva después de guardarla en PostgreSQL. Cada proyecto de prueba tuvo una URL distinta del receptor local. El receptor registró el proyecto, el issue y el ID exacto del evento.

| Caso | Recibo del receptor | Ocurrencia en GoodSentry |
| --- | --- | --- |
| Entrega exitosa | `/success` devolvió HTTP 204 y registró proyecto `1`, issue `1` y evento `becfebd0bc394ced8d5613bd7dd88e5f` | `/projects/1/issues/1/events/becfebd0bc394ced8d5613bd7dd88e5f` |
| Fallo de entrega | `/failure` devolvió HTTP 503 y registró proyecto `2`, issue `2` y evento `c97f48ebe76a4477a891366543116d83` | `/projects/2/issues/2/events/c97f48ebe76a4477a891366543116d83` |

Se abrieron ambas ocurrencias antes y después de reiniciar GoodSentry con el mismo contenedor. Ambas conservaron el mensaje `goodsentry reference: synthetic backend exception` y el frame `captureSyntheticException`. Cada ruta cruzada devolvió HTTP 404. El receptor y PostgreSQL se ejecutaron en el mismo Compose desechable. Los puertos publicados quedaron en loopback y se retiraron los recursos de la prueba al terminar.

La prueba usó el commit `bce19b2b576a06a98c186a8424a5e78135fffe57`, índice OCI local `sha256:851bccc974c08d2e22acd1cf4b509ece680b1114f8208cc945ef7547ccf4714b` y manifiesto Linux amd64 `sha256:ee2a78b12824e5357c925afaba68e0f91a65756b9dcf68fdf49d83a5eb71ebc3`. Se reutilizó el [fixture y SDK del #6], con PostgreSQL externo de la misma imagen fijada.

## Actualización del esquema con datos existentes

Una prueba separada construyó la imagen del #6 desde `git archive c7baa72`, ejecutó `migrate` y capturó una ocurrencia en cada uno de dos proyectos sintéticos. Sobre la misma base, la imagen del #8 ejecutó `migrate` dos veces y recreó solo el contenedor de la aplicación. Las dos ocurrencias previas, `25009bc166294b52b8f9e774e1455a1a` y `d7536a5393c84fefa599a05ce56456fd`, conservaron su mensaje y stack y siguieron visibles solo en su proyecto.

## Reproducción

En la [revisión histórica del #6](https://github.com/jerolan/good-sentry/tree/4943d120d708c92706e0e60b17013c9acfe9be84), ejecutar `bash verify/candidate/smoke.sh` o pasar como argumento el ejecutable del fixture construido para la comparación del #6. Si Docker tiene agotadas sus subredes, seleccionar una libre y pasarla en `SMOKE_SUBNET`. El script construye la imagen, aplica las migraciones y comprueba las ocurrencias y los recibos del receptor. La entrega del producto tiene un límite de tres segundos por intento y un destino vacío la desactiva.

[Issue #8]: https://github.com/jerolan/good-sentry/issues/8
[fixture y SDK del #6]: ../candidate/evidence.md
