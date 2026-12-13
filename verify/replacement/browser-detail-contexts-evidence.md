# Contextos de navegador, aplicación y flujo personalizado

**Contrato documentado.** El [esquema de 7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/shared/schema/contexts.py) reconoce los contextos `app` y `browser`. La [fixture de navegador](../fixtures/browser_sdk.py) envía además un contexto propio `workflow` con valores anidados, en una excepción y un mensaje.

**Referencia observada.** El 13 de diciembre de 2026 UTC, Chromium 156 ejecutó Sentry Browser 11.7.0 (`sha256:a4a58750ed3cc8294182d70fd1681214bc98c84be0d91107318d57d0273240ee`) en el proyecto local notification-link-project. GlitchTip 7.0.0 de Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió la excepción `5f23721ecfbf4faf9bc3d138f7b1c460` y el mensaje `1c93698a45f24ae79c147442617474ff`. Tanto en el detalle como en el JSON almacenado añadió el tipo de navegador y de aplicación, omitió los campos ajenos `channel` y `marker`, y mantuvo el contexto propio.

GoodSentry en `c369d270` leyó los dos registros previos, pero en los suyos omitió ambos tipos y retuvo los dos campos adicionales. Al volver, la referencia presentó esos registros normalizados en el detalle y dejó el JSON almacenado intacto.

**Candidato verificado.** La imagen `sha256:a6b10b2b6f1d65e0b46bea8243de2418aecf7a07cd9db554dd3b2c784f174160` conservó las capturas previas y registró `1dadc8d3798a45338dae65ce3905e6d7` y `de53a707d7de4997b68d32aa146bf01f`. Se comprobaron los tres contextos completos por proyecto, por issue y en la exportación JSON del evento. La aplicación retuvo la memoria numérica, el indicador de primer plano falso y la lista con un objeto anidado. La referencia volvió a leer los cuatro registros en la misma PostgreSQL 18.7, URL y DSN, con un escritor por vez.

Las [aserciones](check.py) se ejecutan con el [reemplazo completo](replacement.sh). La normalización durante la ingesta se aplica a las capturas nuevas después de la depuración. La lectura del detalle también proyecta los campos reconocidos de registros antiguos. No se reescribe la exportación histórica. Quedan por comprobar otros tipos, los campos opcionales ausentes de la muestra y las conversiones de valores.

El ensayo completo pasó con la imagen `sha256:22c573e7895a310e7fd369364f15871d6d50f323da56ba5c305fdbe41523047d`. La huella del catálogo y el historial de migraciones `29b8edac37ac0107e5b73e7664847c102ff40e70df0f38faa9916907593a9f72` se mantuvo sin cambios y no hubo DDL adicional durante el corte local.
