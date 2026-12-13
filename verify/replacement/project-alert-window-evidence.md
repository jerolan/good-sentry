# Caducidad de eventos en una alerta de frecuencia

**Documentado.** La [evaluación periódica de la referencia](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/tasks.py)
limita el recuento al intervalo de la regla y a los ambientes seleccionados.
El [ensayo automático](project-alert-automatic.sh) configuró dos eventos en
tres minutos para un solo ambiente de `automatic-generic-webhook`.

**Referencia observada.** GlitchTip v7.0.0 para Linux amd64
(`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`)
recibió un evento por issue. Tras 185 segundos reales, el primer evento
reciente del mismo issue no produjo aviso durante los 65 segundos de
observación. El segundo reciente sí generó una notificación y el receptor
registró el POST con el título y el enlace del issue.

**Diferencia en la etiqueta.** Para un issue con eventos de dos ambientes,
la referencia mostró `other-environment` en el aviso y el candidato mostró
`local-alert-evaluation`. El [formato de la referencia](https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/alerts/webhooks.py)
toma etiquetas del issue completo. La prueba de vencimiento comprueba
qué eventos activan la alerta. La selección de la etiqueta entre varios
ambientes sigue pendiente en #24.

**Candidato verificado.** Se ensayó la aplicación de
`0e3af1e9259afdcc605cd92fe4cdf898787ed089`, imagen `sha256:8e7d3a59b752c14a908a74566d4787f753462514761f86223e0db6f4474db801`.
El arranque normal conservó los eventos originales y solo registró el
intento al segundo evento reciente. El transporte normal bloqueó el
destino privado. Con el mismo worker y el transporte restringido de prueba,
el receptor registró un único POST del candidato al alcanzarse el umbral.
La referencia volvió a leer las nueve ocurrencias originales y recientes
a través de la API del proyecto. Las tres notificaciones conservaron su
identidad y no se repitieron durante el siguiente ciclo observado.

| Ejecución | Issue | Evento fuera de la ventana | Primer evento reciente | Segundo evento reciente |
| --- | --- | --- | --- | --- |
| Referencia | `1` | `db95d62a5ffa4cc697b07d84ec1eae65` | `d3e08ecd321944069712fa5da35a858e` | `dd4bd1cc01844684bf2661063e290c56` |
| GoodSentry normal | `2` | `de38c73099d240a5b3143aaafbc2ce68` | `2ceb67b7ffb446b9b3a9bfe066bdd691` | `72351941d30642569b6e94a5095f8b4a` |
| GoodSentry con receptor aislado | `3` | `147effb7eaca4aaab49a93a9ce0f18d9` | `d6d9fe88bde541099d3c0cbc5538e374` | `a49f66cea5bb41f5906886de81d0c202` |

El 13 de diciembre de 2026 UTC se usaron Sentry Go 0.50.0, el [cliente del ensayo](../reference/fixture)
en el árbol `936c46ee5209eb33c73a9a730a73882c95cdeeea` y PostgreSQL 18.7.
Se mantuvieron la base, la URL y el DSN con un escritor por vez.
No se modificaron el reloj ni las fechas de los registros.
También se repitieron la regla de dos eventos en diez minutos y el caso
de HTTP 503 con un evento.

```sh
GOODSENTRY_AUTOMATIC_ALERT_EXPIRY=enabled bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
GOODSENTRY_AUTOMATIC_ALERT_THRESHOLD=2 bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
GOODSENTRY_AUTOMATIC_ALERT_RESPONSE=503 bash verify/replacement/project-alert-automatic.sh 10.147.109.0/24
```

La prueba cubre eventos inequívocamente fuera de la ventana. La igualdad
exacta en el límite temporal queda sin medir.
