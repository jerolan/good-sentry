# Listado REST de logs almacenados en PostgreSQL

- Referencia autohospedada GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). Con un token ya aceptado en un detalle de evento, GoodSentry `43d0f5bc4878214eca2bf2360c434773cf2cb1bb` devolvió HTTP 401 al pedir el listado de logs.
- La prueba enfocada partió de cuatro registros estructurados capturados por GlitchTip en dos DSN. La candidata y GlitchTip devolvieron los mismos registros en orden descendente de ID y verificaron el filtro por proyecto, su unión en una organización, valores ausentes, límites y los casos de acceso sin permisos o sin sesión.
- GlitchTip y GoodSentry continuaron el enlace hacia adelante publicado por el otro servicio con la misma URL. El primer total corresponde a la selección. Los totales de páginas siguientes corresponden al contenido de cada página. Se conservaron los DSN originales, una sola PostgreSQL y un servicio escritor a la vez.
- Imagen candidata local `sha256:bf9736dbfa38acda8d6cb5c5c13061e611922ee427ef0872facd1c2394c9dcaa`. Pasaron las pruebas Go, el análisis estático y el smoke del portal nativo. El replay completo incluye el listado, el conteo por página y el detalle de datos previos.
- Quedan por comprobar filtros adicionales, intervalos explícitos, otros transportes, escritura propia y archivo.
