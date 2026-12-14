# Tipos JSON en los contextos del SDK web

**Documentado.** El [esquema de contextos](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/shared/schema/contexts.py) identifica campos de navegador, aplicación, GPU y respuesta. La primera prueba esperaba conversión automática. El evento `311745ba791a4f358f5387c15fe68055` de la referencia conservó los tipos recibidos.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió en notification-link-project la excepción `700cf1f4ebd54646929cbf2ba2052005` y el mensaje `9468eee0a9c541dc8d66ad242912de23`. La [fixture](../fixtures/browser_sdk.py) (blob `9c6725bdd439a43a3aa782a7c8d8dfe937832e6f`) ejecutó Sentry Browser 11.7.0 (`sha256:a4a58750ed3cc8294182d70fd1681214bc98c84be0d91107318d57d0273240ee`) en Chromium 156. La excepción usó tipos previstos y se descartaron los atributos adicionales. El mensaje conservó los tipos alternativos y los atributos adicionales de esos cuatro contextos. En ambos casos se añadió el campo `type`.

| Contexto y campo | Excepción | Mensaje |
| --- | --- | --- |
| browser.version | `"14.2"` | `14.2` |
| app.app_build | `"702"` | `702` |
| app.app_memory | `4096` | `"4096"` |
| app.in_foreground | `false` | `"false"` |
| gpu.memory_size y max_texture_size | `512`, `8192` | `"512"`, `"8192"` |
| gpu.supports_ray_tracing y supports_compute_shaders | `false`, `true` | `0`, `"true"` |
| response.status_code | `202` | `"202"` |

**Candidata verificada el mismo día.** GoodSentry `5bb54caf` (`sha256:57368449b13001c0fd556cea9ffceefc5826e63fcf74fe3d7c9f6ef3998ef632`) leyó los dos eventos previos y recibió `a5cbfdd7154b4be0b32b6a56d29e0c9f` y `1eb79dad6bcb4616b619782e0b244211`. Al volver, la referencia leyó los cuatro eventos. Las [aserciones](check.py) comparan los valores y tipos de los campos en el detalle por proyecto, el detalle por incidencia y el JSON almacenado. El comportamiento coincidió sin cambios en la aplicación.

Repetir con `bash verify/replacement/replacement.sh 10.147.110.0/24`. El ensayo completo alterna los servicios sobre PostgreSQL 18.7 con un escritor a la vez, la misma URL y el mismo DSN. La compilación local usó tmpfs para temporales y caché. Esta muestra no cubre todas las combinaciones posibles de campos.
