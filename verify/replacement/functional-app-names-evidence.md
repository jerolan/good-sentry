# Nombres funcionales en el código de GoodSentry

**Documentado.** La [spec #9](https://github.com/jerolan/good-sentry/issues/9)
pide que los componentes se nombren por función. Las aplicaciones ya
instrumentadas conservan sus URL y DSN. La [tabla de configuración](README.md#goodsentry-configuration-for-the-one-time-cutover)
indica qué valores se conservan en el corte autorizado.

**Referencia observada.** GlitchTip v7.0.0 y PostgreSQL 18.7 aceptaron
la URL existente de reportes CSP y el parámetro de consulta
`glitchtip_key` para autenticar OTLP JSON. Se leyeron los reportes y
los logs con sus IDs, atributos y proyecto.

**Candidato verificado.** La imagen `sha256:ace2ee5e962d815f8af5493aed19437c5cbbfe081951f19271e59263794587fe` usó los valores
equivalentes de operador, firma de cuentas, archivo, depuración y
límites con la configuración de GoodSentry. El [ensayo completo](replacement.sh)
conservó la URL CSP que devuelve el detalle de una clave. Con la misma
clave se enviaron logs OTLP por el parámetro de consulta existente.
La prueba autenticada leyó sus dos registros, identificadores y
atributos. Otro caso conservó el acceso por bearer para protobuf.
La referencia volvió a leer los registros creados después de la
sustitución.

El código usa nombres funcionales y lee el nombre exacto del parámetro
público de un archivo de datos del protocolo. Las tablas existentes,
firmas y URLs conservaron su contrato. Chromium abrió Alerts en la
imagen `sha256:e7407964aa9c9988c6189c170a1ce0eb0bc7374e712f94a2b948bfba04e5c268` al alternar sobre la misma PostgreSQL,
URL y DSN con un escritor a la vez.
