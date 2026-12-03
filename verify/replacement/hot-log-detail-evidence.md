# Detalle REST de logs almacenados en PostgreSQL

- Referencia autohospedada GlitchTip v7.0.0 fijada en [el mapa](../../docs/feature-map.md).
- La referencia aceptó un envelope de prueba con dos logs estructurados y expuso sus detalles. Con el mismo token, GoodSentry `33b5aa7fcb6433d4c3bb4df8e847ef71e8101366` devolvió HTTP 401 en la ruta de detalle del log y HTTP 200 en un detalle de evento ya existente.
- La respuesta de detalle preservó UUIDv7, fecha, severidad, cuerpo, servicio, entorno, host, proyecto, atributos tipados, UUID de traza y span de 16 dígitos hexadecimales. También se comprobaron campos opcionales nulos.
- El acceso por slug o ID de organización funcionó para la sesión de un miembro y tokens con ámbitos de eventos. Se comprobó la ausencia de un log con un UUIDv7 del mismo formato, el aislamiento de la organización y las respuestas para permisos insuficientes o sin credenciales.
- La candidata local `sha256:10da394e649a6db659fa892c38249f5110dd7b68557e62a55d617f679fe179c3` y el GlitchTip que volvió a tomar el servicio leyeron los dos mismos registros con una sola PostgreSQL, URL y DSN. El canal de escritura del envelope en esta prueba fue GlitchTip. Las pruebas Go, el análisis estático y el smoke del portal nativo acompañaron la prueba enfocada.
- Quedan por comprobar la escritura propia y las demás consultas, los transportes de ingesta y el almacenamiento archivado.
