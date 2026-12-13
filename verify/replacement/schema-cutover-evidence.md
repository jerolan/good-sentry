# Reemplazo sin cambios de esquema al arrancar

**Criterio.** La [spec #9](https://github.com/jerolan/good-sentry/issues/9) exige que la aplicación abra la base existente sin prepararla, repararla ni migrarla. El 13 de diciembre de 2026 UTC se hicieron tres ensayos locales independientes con PostgreSQL 18.7 y GlitchTip 7.0.0 para Linux amd64, imagen `sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`. Cada ensayo usó una sola base desechable y alternó los servicios con un escritor por vez.

**Control anterior.** La aplicación de `0a4e0290bf9277c02d99a5fad83bf2d3e8a4f5cf` ejecutó 12 sentencias DDL antes de la comprobación de arranque. El contador pasó de 834 a 846 y cambió la huella del catálogo. Otra observación en el mismo código de aplicación mostró 183 migraciones antes y después. Los rangos diarios de logs pasaron de 7 a 8, los semanales de estadísticas de logs de 4 a 5, los de comprobaciones de monitores de 3 a 4 y los de sus estadísticas de 4 a 5.

**Qué mide la prueba.** Tras detener la referencia, [la comprobación](schema-check.sh) calcula en una transacción de solo lectura una huella SHA-256 de definiciones ordenadas del catálogo e historial de migraciones. Excluye estadísticas físicas y valores de secuencias. Cuenta además las sentencias registradas por PostgreSQL con `log_statement=ddl` en el contenedor desechable. Comprueba que ya existan entradas de la instalación inicial. El ensayo compara ambos valores después de detener el candidato y antes de volver a iniciar la referencia. No exporta ni restaura datos.

**Reemplazo breve verificado.** GoodSentry arrancó con el comando predeterminado una vez. El portal, la API, el SDK de Go 0.50.0, Alerts y los monitores funcionaron durante el ensayo. La referencia volvió a consultar los registros escritos por el candidato, incluidas las reglas y el log con su conteo horario, en la misma base, URL y DSN. Hubo cero sentencias DDL adicionales. La huella inicial y final fue `b6d7646cb8c34b4a14c076469e92b2282df7d9eaa433c74fa36a49c1b01a497e`.

**Operación posterior.** En una ejecución independiente se comprobó la huella `25104a7c4a9fbf14297c4d29fe8eb26527a2f69c4fdd4696b842b7c1924b2f7a` sin DDL adicional al quedar listo el servicio. Transcurrida una hora real, el mantenimiento periódico creó rangos. Se comprobaron los rangos semanales anteriores para estadísticas de logs, comprobaciones y estadísticas de monitores. Se envió por la URL original un log fechado 750 ms antes de la medianoche UTC. GoodSentry devolvió su detalle con la fecha exacta. Al volver, la referencia devolvió ese registro y su conteo horario y mantuvo el DSN. El mantenimiento posterior sí cambia el catálogo. La prueba de esquema intacto cubre la sustitución antes del primer ciclo.

| Ensayo | Imagen local del candidato |
| --- | --- |
| Control anterior | `sha256:1634aa35566e407743a67096723179720e5bf81256764f4d458dfa844559abca` |
| Reemplazo breve | `sha256:4aad272bafdcd9646cec312dc4c985a0e78483fb55824294f4a4aa7075cc1e12` |
| Mantenimiento horario | `sha256:12508a4e7b45f3bed882f173b0e730f36301b9a0d05204a2abdc8a4baf756426` |

Las dos últimas imágenes se construyeron del mismo código de aplicación con la llamada inicial al mantenimiento retirada. Las huellas se comparan dentro de cada ensayo porque cada instalación asigna sus propias identidades de catálogo.

```sh
bash verify/replacement/replacement.sh 10.147.110.0/24
bash verify/replacement/replacement.sh --partition-maintenance 10.147.110.0/24
```

La segunda orden solo selecciona el ensayo local. El contenedor de la aplicación usa el mismo comando en ambos casos. Estas comprobaciones de desarrollo dejan pendiente el ensayo integrado de la revisión final y el corte autorizado.
