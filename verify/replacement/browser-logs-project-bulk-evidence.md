# Selección masiva de proyectos en el navegador de logs

- En [GlitchTip v7.0.0](../../docs/feature-map.md), Chromium abrió el selector de proyectos, seleccionó dos proyectos que coincidían con la búsqueda, seleccionó los tres proyectos sin búsqueda y limpió la selección explícita. Se conservaron nivel, búsqueda, servicio e intervalo. GoodSentry 106756cc3288f2a7cf4cae1104206edecfe92403 ofrecía búsqueda y casillas individuales.
- GoodSentry sha256:e3ea1b30c04f5e80e5127d79ec42d4e00322104b4bffbccb54a42c52eb696603 mantuvo el subconjunto de coincidencias, seleccionó todos los proyectos disponibles y restableció el listado de toda la organización con los demás filtros. Chromium verificó registros previos y uno nuevo al alternar con la misma PostgreSQL, URL y DSN.
- Chromium y el smoke nativo usaron PostgreSQL temporal en memoria y una imagen compacta local. La CI usa el Dockerfile estándar.
