# Abrir enlaces existentes de issues desde alertas

**Documentado.** El [modelo de issues de la referencia](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/issue_events/models.py)
genera un enlace con la organización y el ID del issue. Los
mensajes de alertas pueden conservar ese enlace al alternar
los servicios.

**Referencia observada.** Chromium abrió el enlace autenticado
`/{organización}/issues/{id}` sobre GlitchTip v7.0.0 y mostró
la ocurrencia del SDK. GoodSentry `c4a8c22c` devolvió 404 para
el mismo enlace autenticado sobre la base existente.

**Candidato verificado.** La imagen `sha256:1c70cfca2980450953e29ee846e6ce2d97d70b3284013f806759581161130c4a` pasó la
[prueba de navegador](organization-issue-link-browser.sh). GoodSentry
resolvió la organización y el issue y abrió su vista de proyecto en
el mismo origen. El ensayo incluyó un slug incorrecto, una cuenta de
otra organización y la variante con barra final. La referencia pudo
abrir ambos enlaces al volver.

- Ocurrencia inicial de GlitchTip `eb737b21d1fa423e9f5609cd170a1b33`
- Ocurrencia escrita desde GoodSentry `4a7d3dca4bf7437bad2ca47751e69e02`

Se alternó un escritor sobre PostgreSQL 18.7 con la misma URL y el
DSN original. El [reemplazo completo](replacement.sh) repitió la
apertura autenticada y el rechazo de una organización ajena. La
emisión de alertas con el mensaje de un issue existente sigue
siendo un flujo propio en [#24](https://github.com/jerolan/good-sentry/issues/24).
