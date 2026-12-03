# Búsqueda por nombre en el filtro de proyectos de logs

- En [GlitchTip v7.0.0](../../docs/feature-map.md), Chromium observó el estado sin coincidencias y una coincidencia por nombre sin distinguir mayúsculas. Aplicó el proyecto, conservó los otros filtros y mantuvo el resultado tras recargar. GoodSentry 2dd6c962b02f8994e14204ae154b3a8cb06a57e4 mostraba las casillas de proyecto y carecía del campo de búsqueda.
- GoodSentry sha256:43c4784534752d55fd682f21cb67f66ffd59c866bb595ce634dd27d404fd5e45 comprobó el mismo recorrido con registros previos y un log nuevo. La prueba alternó ambas aplicaciones con la misma PostgreSQL, URL y DSN. La selección masiva queda pendiente de una observación del control en el navegador de referencia.
- Chromium y el smoke nativo usaron PostgreSQL temporal en memoria y una imagen compacta local. La CI usa el Dockerfile estándar.
