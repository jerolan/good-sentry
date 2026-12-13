# Cambiar un webhook de una regla mixta desde Alerts

**Referencia observada.** El 13 de diciembre de 2026 UTC, el [ensayo de edición](project-alert-edit-browser.sh) usó Chromium 156 con Playwright Core 1.56.1 y GlitchTip 7.0.0 para Linux amd64 (`sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`). El propietario editó la segunda URL de una regla con un webhook, correo y otro webhook. La referencia mantuvo los destinatarios 4 y 5 y sustituyó el 6 por el 12. En `0d0c335c` la misma acción no estaba disponible en GoodSentry.

**Candidato verificado.** La imagen `sha256:8debc990657b04807e20421f5bb89da9d9e8ac6b61b2b07e593f5b3c2c0a1a12` conservó los destinatarios 7 y 8 con sus etiquetas y sustituyó el 9 por el 18, sin heredar etiquetas del destino anterior. La primera versión del formulario alteraba el orden del correo al volver a la referencia. Tras la corrección, la [API](project-alert-edit-browser.py) devolvió los tres objetos en el orden 7, 8, 18 y Chromium volvió a abrir el segundo webhook con la URL actualizada.

Se mantuvieron PostgreSQL 18.7, la URL y el DSN con un escritor por vez. Se usaron direcciones reservadas de configuración. La lista abierta en otra pestaña antes del cambio produjo HTTP 409 al intentar guardar. Se comprueban los IDs de los destinatarios bajo el bloqueo de la regla. Este control no detecta cambios que conservan todos los IDs, como renombrar la regla. Una regla con chat siguió fuera del editor y un miembro sin permiso de escritura no pudo abrir el formulario de la lista.

También se repitieron los ensayos de alta, alta de webhooks y envío manual individual. El caso medido cambia una URL. No cubre la edición de etiquetas personalizadas desde el navegador ni la entrega automática de correo.
