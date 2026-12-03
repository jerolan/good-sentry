# Estadísticas horarias REST de logs por organización

- Referencia GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md). GoodSentry `28e790416b8aa1998db1befbd6a95cd13861449a` devolvió HTTP 404 para el listado estadístico pese a aceptar el mismo token en el detalle de eventos.
- Se observaron dos horas UTC y tres series de gravedad dispersas. Se comprobaron el alcance por organización, selección individual y repetida de proyectos, una selección vacía, los ceros en los huecos de cada serie y controles para sesión, ámbitos de eventos y permisos insuficientes.
- GoodSentry `sha256:4bf9fbdef18d1616e2f30c2d66bffa83de7664acac32e078f135b2b6ff306c60` leyó las series originales y añadió un aviso a un proyecto por el DSN existente. GlitchTip devolvió los mismos horarios y conteos al volver. Una sola PostgreSQL, URL y DSN locales para ambas aplicaciones, con un escritor a la vez. Pruebas Go, análisis estático y smoke nativo aprobados.
- La ventana predeterminada se ejerce con registros recientes. La selección explícita de fechas, filtros de nivel y dimensiones de recursos siguen en #22.
