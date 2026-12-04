# #15 · Comentar un issue desde el navegador

**Documentado.** La [API de comentarios fijada](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/comments.py) guarda autor y fecha al publicar. Las rutas de organización permiten editar y borrar un comentario propio. El frontend incluido enlaza la pestaña **Comments** desde el detalle del issue.

**Referencia observada.** El 4 de diciembre de 2026, GlitchTip v7.0.0 (digest `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01`) permitió al usuario de prueba abrir `/recheck-sdk/issues/1/comments` y publicar desde Chromium. El comentario mostró el correo del autor tras publicarse y recargarse. Este navegador no ofreció los controles de edición o borrado en el comentario propio. Con la misma sesión, la ruta de organización aceptó el `PUT` del comentario propio con HTTP 200 y preservó ID, autor y fecha. Aceptó el `DELETE` de un segundo comentario propio con HTTP 204.

**Candidato verificado.** GoodSentry (imagen local `sha256:4594ab6fb7ddb8720515529898a1d3745e28770b8a21c916606b1a29cd8c2a13`) mostró los comentarios previos. Playwright 1.58.2 abrió **Projects → proyecto → Issues → issue → Comments**, publicó con **Add comment**, editó con **Edit comment → Save comment**, y confirmó el borrado de un segundo comentario propio con **Delete comment**. Al recargar se vio el texto editado con el mismo ID, autor y fecha. GoodSentry ofrece controles de autor en el navegador para esas operaciones confirmadas en la API fijada. Pasaron las pruebas locales de `./internal/portal` y `./cmd/goodsentry`.

**Reversión.** GlitchTip leyó desde el navegador y la API los comentarios editados `9` y `11` con el autor y sus fechas. Los comentarios temporales `10` y `12` siguieron ausentes. Se conservó el contenedor PostgreSQL 18.7 `d97732dff417faa77207ab7a9d150ef82a1d3ef982ff3622c93d08cd36fc09cb`, la URL `http://127.0.0.1:45041` y la DSN del [SDK Go 0.50.0](../reference/fixture/) (árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea`). El evento `2ad8747acbec428b8a15affd7e13edcf` se emitió en GlitchTip y `83fe4dcc0c614c7faa396158a6b78641` en GoodSentry. Ambos permanecieron en el issue `1` tras volver. Se detuvo cada servicio antes de arrancar el otro y se retiró la fixture local al terminar.

## Repetir

Prepare un proyecto aislado, una cuenta de fixture de su organización y un evento del SDK Go con la DSN local. En `TRABAJO/sdk.json`, guarde el slug `org`, la `dsn` y `login` con `email` y `password` de la cuenta. En `TRABAJO/comments-proof.json`, guarde el ID del issue como texto en `issue`. Ambos archivos son privados.

Ejecute [las aserciones Playwright](issue-comments-browser.mjs) con argumentos `FASE ORIGEN_LOCAL TRABAJO` en las fases `reference`, `candidate` y `return`. Las dos primeras crean y cambian comentarios de la cuenta de fixture. La última vuelve a leerlos en GlitchTip. El script admite `PLAYWRIGHT_CORE_PATH` y `GOODSENTRY_TEST_CHROMIUM` para instalaciones existentes.
