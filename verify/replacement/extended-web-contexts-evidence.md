# Seis contextos adicionales del evento web

**Contrato documentado.** El [esquema de contextos de 7.0.0](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/shared/schema/contexts.py) identifica otros seis tipos además de los comprobados con el [SDK Go](hot-error-contexts-evidence.md) y los [contextos de aplicación y navegador](browser-detail-contexts-evidence.md).

**Referencia observada.** El 13 de diciembre de 2026 UTC, GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`) recibió la excepción `532556e70aac474b96653ae2cd3c77b1` y el mensaje `2ed343906233461ab813e1e41f97e109` de notification-link-project. La [fixture](../fixtures/browser_sdk.py) ejecutó Sentry Browser 11.7.0 (`sha256:a4a58750ed3cc8294182d70fd1681214bc98c84be0d91107318d57d0273240ee`) en Chromium 156. El SDK aplicaba la configuración regional del navegador antes del envío, por lo que se fijó el valor en `beforeSend`. La referencia añadió el tipo y descartó el atributo de prueba ajeno al esquema. En GoodSentry `9f8e2df7`, los registros previos eran legibles y los nuevos carecían de tipo.

**Candidato verificado.** La imagen `sha256:dfb05e2b733cf02a96d31b2a720b35bdb59707f6301866f68ca6507d1efe5e4e` recibió `b5b800ebac644b85b62295b13fda39dd` y `8256103872a24c21993cf8bffb8f8197`. La referencia volvió a leer los cuatro eventos con los valores esperados. Las [aserciones](check.py) comparan el objeto de cada tipo en el detalle por proyecto, por issue y en el JSON almacenado. Se mantuvieron PostgreSQL 18.7, URL y DSN, con un escritor por vez.

| Tipo | Valores contrastados |
| --- | --- |
| gpu | Nombre, memoria y soporte de trazado de rayos en falso |
| culture | es-MX, America/Mexico_City y formato de 24 horas |
| state | Página del flujo y una lista de números |
| cloud_resource | Objetos anidados de región y host sintéticos |
| response | Estado HTTP 202 |
| replay | Identificador sintético asociado al evento |

El ensayo solo compara metadatos de evento. No prueba grabación de sesiones, proveedores de nube ni hardware gráfico. Los campos omitidos de la muestra y la conversión de tipos siguen sin cobertura.

El [reemplazo completo](replacement.sh) pasó con la imagen `sha256:272ddb09fd9a81fd199960312f897b2438aee4d331edf81aa453651b4336ccc5`. Se mantuvo la huella del esquema y las migraciones `c1c550af4fd58819d50e0d28421df02000709299b51d28df66511c31f2916efe` y no hubo DDL adicional durante el corte local.
