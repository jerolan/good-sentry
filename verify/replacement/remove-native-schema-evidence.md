# Retiro del esquema nativo de GoodSentry

**Documentado.** La [spec #9](https://github.com/jerolan/good-sentry/issues/9)
establece el esquema PostgreSQL existente como único contrato. La
[prueba de arranque](single-schema-startup-evidence.md) verifica la
apertura de Alerts sin selector y la continuidad del SDK. El
[#331](https://github.com/jerolan/good-sentry/issues/331) retira las
migraciones y el adaptador que el arranque ya había dejado de usar.

**Referencia observada.** GlitchTip v7.0.0 y PostgreSQL 18.7 alojaron
los proyectos y DSN de prueba. El ensayo observó la ingestión de
errores, la respuesta de duplicados en `store`, los reportes CSP y la
lectura de releases, repositorios y alertas.

**Candidato verificado.** La imagen local `sha256:996e222b348fb6cc736c3089a828b822e07fd8975af452c1cee2c2ffa8a9365e` pasó el
[ensayo bidireccional](replacement.sh). GoodSentry leyó los eventos y
los repositorios registrados en la referencia. La referencia volvió
a leer los eventos y el repositorio registrados por GoodSentry. La
sonda de `store` comprobó el ID devuelto y el HTTP 422 al repetirlo.
El ensayo conservó los ID de los reportes CSP y las reglas de alertas.

Chromium verificó el inicio de sesión, la navegación a Alerts y el
aislamiento de proyectos en la imagen `sha256:53c2b39f8a734fc25fdade1414bde9bb2b2be1f56b683f3a1e1465514b4c5752`.
GlitchTip volvió a mostrar las reglas al regresar sobre la misma
PostgreSQL, URL y DSN. Cada ensayo tuvo un escritor por vez.

El código del binario conserva la comprobación de esquema de solo
lectura y las operaciones del esquema existente. La [evidencia
histórica del piloto](../pilot/evidence.md) corresponde al producto
que usaba el esquema retirado. Los ensayos de esta revisión se
ejecutaron fuera de producción.
