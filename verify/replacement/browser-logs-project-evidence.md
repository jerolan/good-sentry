# Filtro de proyecto en el navegador de logs

- En [GlitchTip v7.0.0](../../docs/feature-map.md), Chromium seleccionó primero un proyecto y luego dos. Al recargar conservó la selección. La página sin parámetro de proyecto volvió a mostrar registros de ambos proyectos sin perder servicio, nivel ni búsqueda. GoodSentry fcbbdb07bf2ff7cd7881ec73e8800d5dd272026e mostraba los registros de la organización y carecía de selector.
- GoodSentry sha256:8f756fe83f04a2f802ec4101c8a077f0d2ac2e5a09eb6ce3bcc2b0e28a0b43e4 aplicó y restauró la selección de uno y dos proyectos y volvió a mostrar ambos al desmarcar los controles. Un identificador de otra organización devolvió cero registros y el control genérico del proyecto no disponible.
- Las dos aplicaciones leyeron registros anteriores y nuevos en la misma PostgreSQL y URL, con el mismo DSN y un escritor activo. Chromium y smoke nativo usaron la imagen compacta local. La CI usó el Dockerfile estándar.
