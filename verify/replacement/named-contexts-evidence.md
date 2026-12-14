# Contextos del navegador con nombre y tipo independientes

**Documentado.** El [esquema de contextos](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/shared/schema/contexts.py) permite seleccionar el tipo mediante `type`. En `ee58351f`, el JSON del evento `c4bbdf409a9b47bf970d8ad857545fd4` conservó un atributo extra en `secondary` aunque ambos detalles REST lo omitieron.

**Referencia observada el 14 de diciembre de 2026 UTC.** GlitchTip 7.0.0 Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió en notification-link-project la excepción `2ac4c24eb33e4dd08f7b78aee252303f` y el mensaje `482620e3c7b44d21909359ebbf1f3967`. La [fixture](../fixtures/browser_sdk.py) (blob `cb54dd2ed4a6a78c29bcc1921824401963074490`) usó Sentry Browser 11.7.0 (`sha256:a4a58750ed3cc8294182d70fd1681214bc98c84be0d91107318d57d0273240ee`) en Chromium 156.

| Nombre | Tipo enviado | Resultado |
| --- | --- | --- |
| secondary | device | Conservó el modelo External y online en falso. Omitió el campo extra. |
| upstream | response | Conservó el estado 204 y omitió el campo extra. |
| checkout | flow | Conservó el campo personalizado y la lista con un entero y un booleano. |
| replay | browser en el mensaje | Conservó Embedded y versión 1, sin el campo extra. En la excepción se conservó el identificador de replay. |

**Candidata verificada el mismo día.** GoodSentry #417 sobre `ee58351f` (`sha256:471484701880cf4b2648dd6b2739c1df27f16855063f14621311cb82b76013c6`) leyó las capturas previas y recibió `ece5bb9eaa66408c9a92f626070ee066` y `1444f9e06fa34a8c8edd2674d6d0be6b`. Al volver, la referencia confirmó los cuatro eventos en el detalle por proyecto, por incidencia y en el JSON almacenado. El cambio afecta a capturas web nuevas. Se mantuvieron los nombres originales y el tipo explícito prevaleció sobre el nombre reservado.

Repetir con `bash verify/replacement/replacement.sh 10.147.110.0/24`. Las [aserciones](check.py) comparan cada contexto en las tres interfaces. El ensayo alterna un escritor a la vez con PostgreSQL 18.7, URL y DSN constantes. La compilación local usó tmpfs para temporales y caché.
