# Selección de niveles en el navegador de logs

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). Chromium seleccionó Warn y Error, cargó más registros, recargó la URL y combinó nivel y búsqueda. El listado de GoodSentry be83d7230de5f301ded8411df1c4a7bad4ce08a7 carecía del selector.
- GoodSentry sha256:97621c69b538b02efef44b585caafb3108df5547b811db407ec0c67d632b2ed0 mostró las opciones y conservó sus valores en la URL, en las consultas y al cargar más resultados. Se verificaron dos niveles, ausencia de registros de otros niveles, búsqueda sin coincidencia y limpieza de filtros.
- Las dos aplicaciones leyeron los registros anteriores y nuevos en la misma PostgreSQL y URL después de la ingesta con el mismo DSN. Chromium y smoke nativo usaron la imagen compacta local y CI usó el Dockerfile estándar.
