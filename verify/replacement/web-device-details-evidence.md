# Dispositivo, sistema operativo, runtime y traza en eventos web

**Documentado.** El [contrato de contextos](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/shared/schema/contexts.py) define los campos opcionales de estos cuatro tipos. En `0c2d2e64`, el evento `4c5ef6ea5ca54de58ae45219a95419fe` coincidió en las dos vistas REST, pero el contexto de dispositivo en el JSON almacenado conservó un atributo ajeno al esquema.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió la excepción `bff3bd2e0a8f41cd9bb7a7743118843f` y el mensaje `324c2efebd6a4616bfb544e00cf60c7c` en notification-link-project. La [fixture](../fixtures/browser_sdk.py) (blob `80a9c6cb4db796f78244872ca9c5f7576f37d2b1`) ejecutó Sentry Browser 11.7.0 (`sha256:a4a58750ed3cc8294182d70fd1681214bc98c84be0d91107318d57d0273240ee`) en Chromium 156. Cada objeto incluyó `type` y omitió `test_field`.

| Contexto | Valores comprobados |
| --- | --- |
| device | Modelo Example, memoria 8192, batería 38.5, carga en falso |
| os | ExampleOS, kernel 1.3, rooted en falso |
| runtime | ExampleRuntime, versión 3.2 y descripción sample |
| trace | IDs de traza, span y padre, operación ui.click, origen manual, tiempo exclusivo 12.5 y muestreo 0.25. La etiqueta view apareció como objeto en la excepción y lista de pares en el mensaje. |

**Candidata verificada el mismo día.** GoodSentry #416 sobre `0c2d2e64` (`sha256:8ffcc6f01ca2b5014891de63c75550e46231edd0b944897348896aecf01ac392`) leyó los eventos previos y recibió `a979cae20a7543619a1109dd3d7f9711` y `3cdac0c3b39f49d78b736a78501bf049`. Al volver, la referencia confirmó los cuatro eventos. Las [aserciones](check.py) comparan valores y tipos por proyecto, por incidencia y en el JSON almacenado. El cambio se aplica al guardar capturas JavaScript por envelope después de la depuración. No modifica registros anteriores.

Repetir con `bash verify/replacement/replacement.sh 10.147.110.0/24`. La prueba completa alterna un escritor a la vez en PostgreSQL 18.7 con la misma URL y DSN. También comprueba que el [JSON del SDK Go](archived-error-json.py) mantenga atributos internos aunque el detalle los omita. La compilación local usó tmpfs para temporales y caché.
