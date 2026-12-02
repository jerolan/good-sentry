# Mapa funcional de GlitchTip autohospedado

El [spec #9] fija el alcance. Cada fila describe un resultado que se puede comprobar desde una interfaz pública. Salvo indicación expresa, los comportamientos proceden de las guías, las notas de versión o el código público indicado en la fila.

## Referencia fijada

| Componente | Identidad |
| --- | --- |
| GlitchTip | [v7.0.0][release] · backend `ff0d7bb2f6fb312305ee23792b14d0f3d751956b` |
| Aplicación web | [v7.0.0][frontend] · `f2d8ae690eeda6ccc7aed84e68b38938e47d57c1`. El [pipeline oficial] descarga el artefacto web del mismo tag. |
| Imagen oficial | `glitchtip/glitchtip:7.0.0` · índice OCI `sha256:c245745b4179667da3aebd73fb8d4f1fd918f7d68ba07d1fd73ea688933b6e01` · manifiesto Linux amd64 `sha256:ffded5293e71141a6018b95857ccd081d1655e4b426d9dfd9938bafbb41db0bc`. [Registro OCI] |
| PostgreSQL | La [versión 7.0][notas] requiere 15 o posterior. La receta local fija `postgres:18.7` por digest. |
| Configuración de prueba | [Compose local], rol integrado, PostgreSQL externo, sin Valkey. Logs y disponibilidad habilitados. Facturación y MCP deshabilitados en esta corrida. |

El 30 de noviembre de 2026, el [endpoint de releases] devolvió v7.0.0 como versión estable más reciente. La versión anunciada en el blog y la etiqueta mayor del registro resolvieron al mismo lanzamiento.

## Evidencia

- **Comportamiento y fuente** registra lo documentado o declarado por la versión. OpenAPI y las rutas de la aplicación identifican superficies que requieren una prueba.
- **Referencia** registra resultados observados en la imagen fijada. `Pendiente` significa que el resultado completo del flujo queda por observar.
- **GoodSentry** registra resultados comprobados contra una candidata identificada. `Pendiente` incluye flujos con evidencia histórica que requieren volver a verificarse.
- [Corrida de la referencia v7.0.0][prueba 7] · [evidencia histórica del #3][mapa #3]. El [#11] acredita el primer error SDK con una [corrida bidireccional sobre la misma base][reemplazo SDK].

## Cuenta, organización y proyectos

| Flujo | Comportamiento y fuente | Referencia | GoodSentry |
| --- | --- | --- | --- |
| Inicio y cierre de sesión con contraseña | Abrir una sesión con credenciales existentes, consultar los proyectos e issues de las organizaciones de la cuenta y cerrar la sesión. [Inicio] · [rutas web] · [rutas HTTP] | Inicio, cierre, alcance por organización y requisito de segundo factor observados. [Corrida][prueba sesión] | Operador nativo y cuenta compartida de lectura verificados. Las cuentas con MFA conservan su requisito de segundo factor. [Corrida][prueba sesión] · [#42] |
| Inicio de sesión con autenticador TOTP existente | Completar el segundo paso por teclado después de la contraseña de una cuenta ya inscrita. [rutas web] · [formulario TOTP] | Chromium verificó que el perfil requiere completar el código. Se observaron los estados pendiente, código incorrecto y sesión autenticada. [Corrida][prueba inicio TOTP] | Ambos servicios iniciaron sesión con la misma cuenta y respetaron el registro activo de código usado del otro en la caché PostgreSQL. Verificados cancelación, alias, alcance y cierre de sesión. [Corrida][prueba inicio TOTP] · [#134] |
| Inicio de sesión con código de respaldo existente | Completar el segundo factor de una cuenta inscrita con un código generado o migrado. [rutas web] · [formulario TOTP] | Chromium verificó códigos nuevos, incorrectos y ya usados y los dos formatos de almacenamiento. [Corrida][prueba inicio respaldo] | Ambos servicios respetaron el consumo del otro sobre la misma PostgreSQL. Se verificaron el acceso, los recuentos y un solo consumo concurrente. [Corrida][prueba inicio respaldo] · [#137] |
| Iniciar sesión con un correo secundario registrado | Usar la contraseña de la cuenta con un alias pendiente o verificado y conservar la identidad original. [cuentas] · [rutas HTTP] | GlitchTip aceptó ambos estados, normalizó la entrada y prefirió la asociación verificada en un alias compartido. [Corrida][prueba sesión correo alterno] | Se verificaron ambas identidades sobre una PostgreSQL, la precedencia de verificación, correo canónico y requisito de MFA. [Corrida][prueba sesión correo alterno] · [#122] |
| Primer acceso y configuración pública | Completar configuración inicial, seleccionar organización y consultar configuración pública. [Inicio] · [rutas web] · [rutas HTTP] | Configuración pública observada. [Corrida][prueba 7] | Pendiente |
| Alta y recuperación de cuenta | Registrarse cuando está permitido, confirmar correo, recuperar contraseña y aceptar una invitación. [Instalación] · [rutas web] · [rutas HTTP] | Registro REST con contraseña y estados de validación observados. [Corrida][prueba alta contraseña] | Parcial. Alta con contraseña por REST y desde el navegador, confirmación con SMTP, solicitud de recuperación por REST y en el navegador para direcciones verificadas y uso del enlace por ambas vías verificados abajo. Verificada la aceptación por REST y desde el navegador de una invitación pendiente para su destinatario con cuenta existente. Pendientes las invitaciones para cuentas nuevas y demás métodos de alta. GoodSentry exige verificar la dirección antes de enviar un enlace de recuperación. |
| Registrarse desde el navegador con correo y contraseña | Abrir el formulario según la configuración de la instancia, confirmar la contraseña y continuar a la primera organización. [rutas web] · [API de alta] | Chromium observó los estados abierto y cerrado, la validación, el registro por teclado y el regreso al portal para una cuenta existente. [Corrida][prueba alta contraseña portal] | GoodSentry conservó el correo ante un error y abrió la sesión y el formulario de organización tras el alta. GlitchTip volvió a abrir la misma cuenta y su organización sobre una PostgreSQL y URL. [Corrida][prueba alta contraseña portal] · [#171] |
| Registrarse por REST con correo y contraseña | Abrir una sesión para una cuenta nueva en una instancia que permite el registro. [API de alta] | GlitchTip normalizó el correo, inició sesión, guardó una dirección principal sin verificar y devolvió errores por entradas inválidas o duplicadas. Con usuario existente y registro cerrado devolvió 403. [Corrida][prueba alta contraseña] | El registro requiere habilitación explícita. GoodSentry y GlitchTip abrieron las cuentas creadas por el otro sobre una PostgreSQL y URL, con las contraseñas originales y la misma dirección principal. [Corrida][prueba alta contraseña] · [#166] |
| Entregar la confirmación del alta REST con contraseña | Abrir la sesión, recibir la confirmación en el correo principal y validar ese correo desde la sesión. [API de alta] · [cuentas] | GlitchTip envió una confirmación mientras la cuenta podía iniciar sesión. Redimir el enlace verificó la dirección y conservó la cuenta. [Corrida][prueba confirmación alta] | Cada servicio redimió el enlace del otro sobre una PostgreSQL y URL. GoodSentry mantuvo el acceso y la dirección sin verificar ante un rechazo del relay local. [Corrida][prueba confirmación alta] · [#167] |
| Solicitar por REST un enlace de recuperación para el correo principal | Enviar el enlace a la dirección principal verificada que coincide con el correo de la cuenta. [API de recuperación] | GlitchTip devolvió 200 para dirección conocida o desconocida y con el correo desactivado. Con correo activo envió el enlace o un aviso sin enlace, según la dirección. [Corrida][prueba solicitar recuperación] | GoodSentry entregó el enlace y mantuvo la respuesta anónima. Los enlaces emitidos por cada servicio funcionaron en el otro sobre una PostgreSQL y URL. [Corrida][prueba solicitar recuperación] · [#174] |
| Solicitar desde el navegador un correo de recuperación | Abrir el formulario desde inicio de sesión y solicitar correo para una dirección principal canónica verificada. [Formularios de recuperación] | Chromium observó el foco inicial, la validación en línea y la misma confirmación para direcciones conocidas y desconocidas. La ruta siguió disponible con el correo desactivado. [Corrida][prueba solicitar recuperación portal] | El formulario conservó el correo inválido, mantuvo el resultado anónimo y no repitió la solicitud al recargar. GlitchTip usó el enlace enviado por GoodSentry para abrir la misma cuenta sobre una PostgreSQL y URL. [Corrida][prueba solicitar recuperación portal] · [#175] |
| Recuperar por una dirección alternativa verificada | Solicitar un enlace a una dirección verificada secundaria, principal promovida o anterior principal. [API de recuperación] | GlitchTip entregó a las tres direcciones verificadas. Su vista previa mostró el correo principal vigente y mantuvo el identificador y texto de la cuenta canónica. [Corrida][prueba recuperación dirección verificada] | Ambos servicios abrieron la misma cuenta al alternar sobre una PostgreSQL y URL. Se verificaron los destinatarios, la selección principal y los enlaces en ambos sentidos. GoodSentry exige verificar la dirección antes de enviar el enlace. [Corrida][prueba recuperación dirección verificada] · [#176] |
| Restablecer la contraseña desde un enlace en el navegador | Abrir el enlace, confirmar la contraseña nueva y volver a iniciar sesión. [rutas web] · [API de recuperación] | Chromium observó el foco, la validación, el regreso a inicio de sesión y el error tras usar un enlace consumido. [Corrida][prueba recuperar contraseña portal] | GoodSentry usó el enlace emitido por GlitchTip y conservó identidad y correo verificado. Al alternar sobre una PostgreSQL y URL, ambas aplicaciones abrieron la misma cuenta con la nueva contraseña. [Corrida][prueba recuperar contraseña portal] · [#173] |
| Usar por REST un enlace existente para recuperar la contraseña | Consultar el enlace recibido, cambiar la contraseña e iniciar sesión de nuevo. [rutas HTTP] · [API de recuperación] | GlitchTip remitió el enlace con correo habilitado, informó la cuenta y exigió nuevo inicio de sesión después del cambio. La clave usada y la sesión anterior dejaron de funcionar. [Corrida][prueba recuperar contraseña] | GoodSentry usó el enlace emitido por GlitchTip con la misma PostgreSQL y URL. Ambos servicios rechazaron la contraseña anterior y conservaron identidad, correo verificado y acceso de una segunda cuenta. [Corrida][prueba recuperar contraseña] · [#172] |
| Perfil y MFA | Editar perfil y correos, cambiar contraseña, activar MFA, gestionar códigos de recuperación y preferencias de notificación. [rutas web] · [cuentas] | Lectura del perfil por REST observada. [Corrida][prueba perfil REST] | Parcial. Lectura y edición del perfil propio por REST verificadas abajo. Nombre, zona horaria y tema editables en el portal. Verificados el listado, alta y retiro de correos secundarios, confirmación, reenvío y selección de la principal. Cambio de contraseña existente por REST y desde el perfil verificado. Suscripción predeterminada de notificaciones verificada por REST y en el perfil. Excepciones por proyecto verificadas por REST y en el perfil. Inicio con TOTP o código de respaldo existente y consulta de autenticadores por REST y en el perfil verificados. Alta TOTP y consulta y regeneración de respaldo por REST verificadas. Regeneración, copia y descarga desde el perfil verificadas. El asistente de alta del primer TOTP está verificado. El retiro del último TOTP por REST y desde el perfil está verificado. La selección entre TOTP y llave durante el inicio está verificada. El retiro de TOTP conservando una llave está verificado por REST y desde el perfil. El alta de una llave estándar con TOTP activo está verificada por REST y desde el perfil. El retiro de llaves conservando TOTP está verificado por REST y desde el perfil. El retiro por REST sin TOTP conservando otra llave está verificado. El retiro de la última llave sin TOTP, la limpieza de respaldos y el inicio posterior con contraseña están verificados por REST. El retiro desde el perfil sin TOTP conservando otra llave está verificado. El retiro de la última llave desde el perfil sin TOTP y la confirmación de la limpieza de respaldos están verificados. El alta por REST de la primera llave estándar sin TOTP está verificada. El alta por REST de otra llave sin TOTP, conservando las anteriores, está verificada. El cambio de nombre de llaves por REST está verificado. El alta por REST de una passkey residente con TOTP activo está verificada. El inicio por REST con una passkey residente y verificación del usuario está verificado. El alta por REST de la primera passkey residente y de una adicional para un dueño sin TOTP está verificada. |
| Usar un código de respaldo en una cuenta con solo llave de seguridad | Cambiar entre llave y respaldo después de la contraseña, completar MFA con un código vigente y conservar la llave. [rutas web] · [formulario TOTP] | GlitchTip aceptó un código de la cuenta con llave, redujo el recuento y preservó los metadatos de la llave. [Corrida][prueba respaldo WebAuthn] | Chromium verificó el cambio por teclado y la cancelación. Ambos servicios respetaron el consumo del otro sobre una PostgreSQL, abrieron la misma cuenta y conservaron la llave. [Corrida][prueba respaldo WebAuthn] · [#148] |
| Elegir la llave o la aplicación en una cuenta con ambos factores | Cambiar de método tras la contraseña y abrir la sesión con una llave o una aplicación ya registrada. [rutas web] · [inicio WebAuthn] | Chromium confirmó que la cuenta mixta ofreció ambos factores y el respaldo, y aceptó la llave y la aplicación en sesiones separadas. [Corrida][prueba MFA mixta] | Chromium cambió de método por teclado y abrió dos sesiones de la misma cuenta con los factores existentes. GlitchTip volvió a aceptar la misma llave sobre la misma PostgreSQL. [Corrida][prueba MFA mixta] · [#149] |
| Iniciar sesión con una llave de seguridad WebAuthn existente | Completar MFA con la contraseña y una llave no descubrible ya registrada por el dueño. [rutas web] · [inicio WebAuthn] | Chromium registró una llave USB virtual, completó el flujo con la misma cuenta y observó el uso de la credencial vigente. [Corrida][prueba inicio WebAuthn] | Un solo autenticador de Chromium permaneció activo al alternar entre GlitchTip y GoodSentry sobre una PostgreSQL. Cada servicio abrió la misma cuenta y leyó el último uso de la misma llave. [Corrida][prueba inicio WebAuthn] · [#147] |
| Iniciar sesión por REST con una passkey residente | Solicitar opciones sin identificar al dueño, usar una credencial residente y abrir la sesión. [API de autenticadores] | GlitchTip devolvió opciones sin lista de llaves y abrió la cuenta verificada con un método WebAuthn sin contraseña. [Corrida][prueba inicio passkey] | GoodSentry validó la credencial con verificación del usuario, abrió la sesión y conservó TOTP y respaldos. Ambos servicios aceptaron la misma llave sobre una PostgreSQL y URL. [Corrida][prueba inicio passkey] · [#164] |
| Registrar una passkey residente por REST sin TOTP | Dar de alta la primera llave residente o agregar otra llave a una cuenta verificada. [API de autenticadores] | GlitchTip generó códigos de respaldo para la primera llave. Al agregar otra, conservó la llave anterior y los códigos existentes. [Corrida][prueba alta passkey sin TOTP] | GoodSentry mantuvo las sesiones activas y ambos servicios aceptaron la nueva passkey para iniciar sesión en la misma cuenta sobre una PostgreSQL y URL. [Corrida][prueba alta passkey sin TOTP] · [#165] |
| Registrar una passkey residente por REST con TOTP activo | Solicitar una credencial residente con verificación del usuario y registrar el dispositivo. [API de autenticadores] | GlitchTip pidió residencia y verificación cuando el parámetro está presente y conservó TOTP y respaldos. [Corrida][prueba alta passkey TOTP] | GoodSentry registró la credencial residente, conservó la sesión y los factores y la aceptó como llave. GlitchTip también abrió la misma cuenta sin contraseña tras regresar sobre una PostgreSQL. [Corrida][prueba alta passkey TOTP] · [#163] |
| Renombrar una llave de seguridad por REST | Cambiar la etiqueta de una llave propia con sesión de navegador. [API de autenticadores] | GlitchTip recortó el nombre, conservó ID y fechas, y devolvió errores para campos ausentes, elección desconocida o nombre demasiado largo. [Corrida][prueba renombrar llave] | Ambos servicios leyeron los cambios del otro sobre una PostgreSQL. GoodSentry conservó las sesiones y los respaldos, y la llave original abrió la cuenta en ambos servicios. [Corrida][prueba renombrar llave] · [#162] |
| Registrar otra llave de seguridad por REST sin TOTP | Agregar una llave estándar a una cuenta verificada que usa llaves y respaldos. [API de autenticadores] | GlitchTip excluyó la llave original de la ceremonia, conservó el respaldo y aceptó un inicio nuevo con la segunda llave. [Corrida][prueba alta otra llave] | GoodSentry conservó dos sesiones y el respaldo. Chromium autenticó ambas llaves y GlitchTip aceptó la nueva sobre una PostgreSQL. [Corrida][prueba alta otra llave] · [#161] |
| Registrar la primera llave de seguridad por REST sin TOTP | Registrar una llave estándar en una cuenta verificada que usa contraseña. [API de autenticadores] | GlitchTip generó respaldos, conservó la sesión y exigió MFA en un inicio nuevo. [Corrida][prueba alta primera llave] | GoodSentry conservó dos sesiones y generó diez respaldos. La nueva llave abrió la cuenta en ambos servicios sobre la misma PostgreSQL y GlitchTip leyó el mismo respaldo. [Corrida][prueba alta primera llave] · [#160] |
| Retirar la última llave desde el perfil sin TOTP | Confirmar la vuelta al inicio con contraseña y la eliminación de respaldos cuando se retira la última llave. [rutas web] · [alta WebAuthn] | Chromium canceló y confirmó el retiro, conservó la sesión y leyó el catálogo vacío sin respaldos. [Corrida][prueba retiro última llave perfil] | GoodSentry verificó foco, limpieza, dos sesiones y una confirmación desactualizada. La contraseña original abrió la misma cuenta en ambos servicios sobre una PostgreSQL. [Corrida][prueba retiro última llave perfil] · [#159] |
| Retirar una llave desde el perfil sin TOTP conservando otra llave | Confirmar el retiro de una llave y conservar otra para volver a entrar. [rutas web] · [alta WebAuthn] | GlitchTip confirmó el retiro desde el perfil y conservó la otra llave, la sesión y los respaldos. [Corrida][prueba retiro WebAuthn restante perfil] | GoodSentry verificó cancelación, foco, confirmación, dos sesiones y códigos vigentes. La misma llave restante abrió la cuenta en ambos servicios sobre una PostgreSQL. [Corrida][prueba retiro WebAuthn restante perfil] · [#158] |
| Retirar la última llave de seguridad por REST sin TOTP | Retirar la última llave, limpiar los respaldos y volver al inicio con contraseña. [API de autenticadores] | GlitchTip mostró el catálogo vacío, devolvió 404 para los respaldos y aceptó la misma contraseña en una sesión nueva. [Corrida][prueba retiro última llave] | GoodSentry conservó dos sesiones y devolvió el catálogo vacío. Ambos servicios autenticaron al mismo dueño con la contraseña original al alternar sobre una PostgreSQL. [Corrida][prueba retiro última llave] · [#157] |
| Retirar una llave por REST sin TOTP conservando otra llave | Retirar una llave elegida de una cuenta sin aplicación, con otra llave disponible. [API de autenticadores] | GlitchTip retiró la llave seleccionada y conservó la sesión y el mismo conjunto de respaldos. [Corrida][prueba retiro WebAuthn restante] | Ambos servicios leyeron el retiro del otro sobre una PostgreSQL. GoodSentry conservó dos sesiones y los respaldos. La misma llave restante abrió la cuenta en ambos servicios. [Corrida][prueba retiro WebAuthn restante] · [#156] |
| Retirar una llave de seguridad desde el perfil MFA con TOTP activo | Confirmar o cancelar el retiro de una llave elegida desde el perfil de la cuenta. [rutas web] · [alta WebAuthn] | Chromium canceló con Escape y confirmó por teclado, con la otra llave y los respaldos vigentes. [Corrida][prueba retiro WebAuthn perfil] | GoodSentry conservó los factores al cancelar, devolvió el foco y retiró solo la llave confirmada. Un estado obsoleto lleva a actualizar la lista. La otra llave abrió la misma cuenta en ambos servicios sobre una PostgreSQL. [Corrida][prueba retiro WebAuthn perfil] · [#155] |
| Retirar llaves de seguridad seleccionadas por REST con TOTP activo | Retirar las llaves elegidas y conservar los demás factores con una sesión propia. [API de autenticadores] | GlitchTip retiró una llave, rechazó un conjunto con una opción ausente y conservó el respaldo incluso tras retirar la última llave con la aplicación activa. [Corrida][prueba retiro WebAuthn REST] | Ambos servicios leyeron el retiro del otro sobre una PostgreSQL. GoodSentry rechazó elecciones ausentes, mixtas y vacías. La misma llave restante abrió la cuenta en ambos servicios. [Corrida][prueba retiro WebAuthn REST] · [#154] |
| Registrar una llave de seguridad desde el perfil MFA | Abrir la ceremonia del navegador, nombrar la llave y confirmar el alta con TOTP activo. [rutas web] · [alta WebAuthn] | Chromium abrió la ceremonia por teclado, guardó un nombre y vio la llave junto a la aplicación y los respaldos. [Corrida][prueba alta WebAuthn perfil] | Chromium verificó foco, alta, recuperación de una respuesta perdida y lectura de la llave. La misma llave abrió la cuenta en ambos servicios sobre una PostgreSQL. [Corrida][prueba alta WebAuthn perfil] · [#153] |
| Registrar una llave de seguridad por REST con TOTP activo | Solicitar opciones y registrar una llave estándar con una sesión propia y correo verificado. [API de autenticadores] | Chromium inscribió dos llaves en GlitchTip, observó la exclusión de la primera y conservó los respaldos. [Corrida][prueba alta WebAuthn REST] | GoodSentry inscribió una llave, conservó la sesión y los respaldos, e incluyó la llave en las opciones siguientes. La misma llave abrió la cuenta en ambas aplicaciones sobre una PostgreSQL. [Corrida][prueba alta WebAuthn REST] · [#152] |
| Consultar autenticadores de la cuenta por REST | Leer metadatos TOTP, recuento de códigos de recuperación y llaves de seguridad con una sesión de navegador. [API de autenticadores] | Se observaron el catálogo vacío, los tres tipos, el recuento tras usar un código y el 401 antes del segundo factor o con solo token. [Corrida][prueba catálogo autenticadores] | Ambas aplicaciones leyeron los metadatos sobre la misma PostgreSQL. Se verificaron códigos migrados, fecha de último uso y aislamiento entre dos cuentas. [Corrida][prueba catálogo autenticadores] · [#135] |
| Consultar códigos de respaldo disponibles por REST | Obtener los códigos vigentes y metadatos de la cuenta mediante una sesión de navegador. [API de autenticadores] | Se observaron los formatos generado y migrado, marca de primera lectura y alcance de cuenta. [Corrida][prueba códigos disponibles] | Ambos servicios devolvieron los códigos restantes sobre una PostgreSQL. Se verificaron aislamiento, consumo, marca estable y respuesta sin caché. [Corrida][prueba códigos disponibles] · [#139] |
| Regenerar códigos de respaldo por REST | Obtener un juego nuevo de respaldo para una cuenta con un factor inscrito. [API de autenticadores] | Se observaron diez códigos, nueva marca de lectura, rechazo sin factor y aceptación con un alias pendiente. [Corrida][prueba regeneración respaldo REST] | Ambos servicios leyeron y usaron el juego del otro sobre una PostgreSQL. Verificados el reemplazo de un juego migrado, el rechazo de un código anterior y una consulta que conservó un juego completo mientras ocurría la rotación. [Corrida][prueba regeneración respaldo REST] · [#140] |
| Regenerar y guardar códigos de respaldo desde el perfil MFA | Crear un juego nuevo y guardarlo por copia o descarga de texto desde la pantalla MFA. [rutas web] · [pantalla MFA] | Chromium observó activación directa por teclado, acción completada deshabilitada y copia y descarga del mismo juego. [Corrida][prueba regeneración respaldo perfil] | Ambos servicios verificaron el guardado. GlitchTip autenticó a la misma cuenta con un código generado desde el perfil de GoodSentry sobre la misma PostgreSQL. [Corrida][prueba regeneración respaldo perfil] · [#141] |
| Agregar TOTP por REST a una cuenta con una llave de seguridad | Activar la aplicación desde una cuenta que ya usa una llave y códigos de respaldo. [API de autenticadores] | GlitchTip entregó la vista previa, aceptó el código y conservó la llave, sesión y respaldo. [Corrida][prueba alta TOTP con llave] | GoodSentry conservó dos sesiones y los mismos factores previos. Los dos métodos abrieron sesiones nuevas. Al volver sobre una PostgreSQL, GlitchTip leyó la nueva aplicación y la llave original. [Corrida][prueba alta TOTP con llave] · [#138] · [#149] |
| Consultar y activar un autenticador TOTP por REST | Consultar el factor inscrito o iniciar una configuración de la sesión y confirmar un código de seis dígitos. [API de autenticadores] | Se observaron la rotación de la vista previa, el bloqueo por una dirección pendiente y la conservación de las sesiones ya autenticadas. [Corrida][prueba alta TOTP REST] | Ambos servicios leyeron el alta del otro sobre una PostgreSQL. La confirmación conservó dos sesiones activas, dejó metadatos de respaldo y exigió TOTP en un inicio nuevo. [Corrida][prueba alta TOTP REST] · [#138] |
| Retirar el último TOTP desde el perfil MFA | Confirmar el retiro de la aplicación desde el perfil, conservar la sesión y volver al inicio por contraseña. [rutas web] · [asistente TOTP] | Chromium observó cancelación sin cambios y confirmación por teclado, con catálogo vacío y la misma sesión al terminar. [Corrida][prueba retiro TOTP perfil] | Chromium verificó foco, cancelación, reintento y sesión. Al volver sobre la misma PostgreSQL, GlitchTip aceptó contraseña y leyó el catálogo vacío. [Corrida][prueba retiro TOTP perfil] · [#146] |
| Retirar la aplicación desde el perfil conservando la llave | Quitar TOTP desde el perfil y conservar la llave, el respaldo y el requisito de MFA. [rutas web] · [asistente TOTP] | Chromium canceló y confirmó por teclado y observó la misma llave y los códigos intactos al retirar la aplicación. [Corrida][prueba retiro TOTP perfil con llave] | Chromium verificó el texto, el foco, la cancelación y la vista actualizada. GoodSentry y GlitchTip aceptaron la misma llave sobre la misma PostgreSQL. [Corrida][prueba retiro TOTP perfil con llave] · [#151] |
| Retirar TOTP por REST conservando la llave de seguridad | Quitar la aplicación de una cuenta mixta, conservar la llave y el respaldo, y seguir exigiendo MFA en un inicio nuevo. [API de autenticadores] | GlitchTip conservó ambas sesiones, los metadatos de la llave y el juego vigente. El siguiente inicio requirió la llave o un código de respaldo. [Corrida][prueba retiro TOTP con llave] | GoodSentry y GlitchTip abrieron la misma cuenta con la misma llave después del retiro. Ambas sesiones de GoodSentry siguieron vigentes y conservaron los autenticadores restantes sobre la misma PostgreSQL. [Corrida][prueba retiro TOTP con llave] · [#150] |
| Retirar por REST el último autenticador TOTP | Retirar la última aplicación autenticadora y los códigos de respaldo dependientes, conservar las sesiones y volver al inicio por contraseña. [API de autenticadores] | GlitchTip preservó dos sesiones, eliminó ambos tipos de autenticador, aceptó contraseña en un inicio nuevo y devolvió 200 al repetir. [Corrida][prueba retiro TOTP REST] | GoodSentry conservó ambas sesiones, devolvió éxito al repetir y leyó el retiro previo de la referencia. GlitchTip leyó el retiro de GoodSentry sobre la misma PostgreSQL. [Corrida][prueba retiro TOTP REST] · [#145] |
| Completar el alta TOTP desde el perfil MFA | Abrir el asistente, guardar y confirmar los códigos de respaldo, configurar la aplicación mediante QR o clave manual y activar el factor. [rutas web] · [asistente TOTP] | Chromium verificó el teclado, copia y descarga, confirmación, QR y clave manual, y la conservación del juego y la sesión. [Corrida][prueba asistente TOTP] | Chromium decodificó el QR, comprobó el bloqueo por correo pendiente, los reintentos y la reanudación con el juego original. GlitchTip exigió MFA y aceptó un código original sobre la misma PostgreSQL. [Corrida][prueba asistente TOTP] · [#144] |
| Preparar y confirmar códigos de respaldo para el alta MFA | Obtener y confirmar un juego de respaldo durante la configuración desde una sesión de navegador. [configuración de respaldo] · [pantalla MFA] | La vista previa vigente se compartió entre dos sesiones del dueño, caducaba a los cinco minutos y se retiró al confirmar. Confirmar dejó los diez códigos disponibles. [Corrida][prueba vista previa respaldo] | Cada servicio confirmó una vista previa preparada por el otro sobre la misma PostgreSQL, y GlitchTip leyó el juego guardado por GoodSentry. [Corrida][prueba vista previa respaldo] · [#143] |
| Retomar TOTP con códigos de respaldo ya preparados | Iniciar sesión con la contraseña mientras solo existe el juego de respaldo y completar el alta del primer autenticador de aplicación. [API de autenticadores] · [configuración de respaldo] | GlitchTip guardó diez códigos sin activar TOTP, aceptó un nuevo inicio por contraseña y conservó el juego durante el alta posterior. [Corrida][prueba retomar TOTP] | GoodSentry retomó esa cuenta sobre la misma PostgreSQL y conservó el juego al activar TOTP. El siguiente inicio exigió MFA y GlitchTip respetó el consumo de un código al volver. [Corrida][prueba retomar TOTP] · [#142] |
| Ver los autenticadores existentes desde el perfil MFA | Abrir MFA desde el perfil y consultar el estado de la aplicación, los códigos de respaldo y las llaves con su último uso. [rutas web] · [pantalla MFA] | Chromium mostró el estado inscrito, las fechas, el estado vacío y el aviso de confirmación del correo principal. [Corrida][prueba perfil MFA] | Teclado y recarga verificados en las dos aplicaciones sobre una PostgreSQL. GoodSentry mostró los estados inscrito y vacío sin JavaScript. Consultar la pantalla preservó el catálogo. [Corrida][prueba perfil MFA] · [#136] |
| Consultar el perfil de la cuenta por REST | Leer la cuenta autenticada y sus opciones e identidades vinculadas. [cuentas] | GlitchTip devolvió el perfil de la credencial válida y priorizó el token sobre la cookie. [Corrida][prueba perfil REST] | Se verificaron sesiones, tokens, alias, opciones, identidades preexistentes y aislamiento con dos cuentas en la misma base. [Corrida][prueba perfil REST] · [#107] |
| Editar nombre y opciones de la cuenta por REST | Actualizar el perfil propio por nombre y preferencias, con credencial y selector autorizado. [cuentas] | GlitchTip reemplazó opciones, normalizó valores y devolvió 404 con ID de otra cuenta. [Corrida][prueba edición perfil REST] | Ambos servicios persistieron nombre y preferencias en la misma base y conservaron identidad, correo, vínculos y credenciales. [Corrida][prueba edición perfil REST] · [#108] |
| Editar el nombre de la cuenta en el portal | Abrir el perfil, ver el nombre, editarlo o dejarlo vacío y guardar. [cuentas] · [rutas web] | Chromium guardó y borró el nombre con el teclado. [Corrida][prueba nombre perfil portal] | Se verificaron ambos nombres en la misma base, navegación, aislamiento y preferencias conservadas. [Corrida][prueba nombre perfil portal] · [#109] |
| Configurar la zona horaria en el portal | Ver zona del navegador y zona guardada, elegir una zona válida o restaurar el valor por defecto. [cuentas] · [rutas web] | Chromium verificó validación, selección y valor por defecto. [Corrida][prueba zona horaria portal] | Ambos servicios guardaron una zona en la misma base. Se verificaron teclado, recarga, aislamiento y conservación de las demás preferencias. [Corrida][prueba zona horaria portal] · [#110] |
| Elegir el tema del portal | Seleccionar Sistema, Claro u Oscuro, aplicar el cambio y conservarlo al navegar. [cuentas] · [rutas web] | Chromium verificó las tres preferencias y el cambio del sistema. [Corrida][prueba tema portal] | Se verificaron aspecto computado, teclado, recarga, cambio de cuenta y persistencia del tema en la misma base. [Corrida][prueba tema portal] · [#111] |
| Listar correos de la cuenta por REST | Leer sus direcciones registradas y estados de principal y verificación. [cuentas] | GlitchTip mostró solo los tres campos públicos y respetó cuenta, credencial y el límite de 200. [Corrida][prueba lista correos REST] | Se verificaron alias pendiente, estado verificado y límite exacto con dos cuentas independientes sobre la misma base. [Corrida][prueba lista correos REST] · [#112] |
| Consultar correos y su estado en el portal | Ver direcciones registradas, principal y estados de verificación en el perfil propio. [cuentas] · [rutas web] | Chromium mostró filas principal, pendiente y verificada, y el estado sin filas. [Corrida][prueba correos portal] | Se verificaron tres cuentas aisladas y la misma lista en ambos servicios sobre una PostgreSQL. [Corrida][prueba correos portal] · [#113] |
| Quitar un correo secundario por REST | Retirar una dirección secundaria de la cuenta autenticada. [cuentas] | GlitchTip devolvió 204 y retiró la confirmación histórica. Una dirección principal o ajena devolvió 404. [Corrida][prueba retiro correo REST] | Cada servicio quitó una dirección sobre la misma PostgreSQL. Dos solicitudes concurrentes produjeron un 204 y un 404. La principal, el alias de control y la cuenta ajena se conservaron. [Corrida][prueba retiro correo REST] · [#114] |
| Confirmar retiro de un correo secundario desde el perfil | Abrir las acciones de una dirección, revisar cuál se quitará y cancelar o confirmar. [cuentas] · [rutas web] | Chromium verificó cancelación sin DELETE, confirmación por teclado y persistencia tras recarga. [Corrida][prueba retiro correo portal] | Se verificó el panel de revisión, la protección de la dirección principal y de la cuenta ajena, y ambos retiros sobre una misma PostgreSQL. [Corrida][prueba retiro correo portal] · [#115] |
| Verificar por REST un correo secundario con un enlace recibido | Inspeccionar el enlace, confirmar la dirección secundaria y conservar la identidad de la sesión. [cuentas] · [rutas HTTP] | GlitchTip entregó enlaces verificables, distinguió confirmación sin sesión, enlace consumido y conflicto. [Corrida][prueba confirmación correo REST] | El reemplazo usa los mismos enlaces firmados sobre una PostgreSQL y conserva la dirección principal. [Corrida][prueba confirmación correo REST] · [#116] |
| Confirmar un correo secundario desde el enlace en el navegador | Abrir el enlace, iniciar sesión si hace falta y ver la confirmación en el perfil. [cuentas] · [rutas web] | Chromium observó reanudación automática tras autenticarse, una confirmación y el error al reutilizar el enlace. [Corrida][prueba confirmación correo portal] | Se verificaron reanudación, protección de sesión y estado de la dirección en ambos servicios sobre la misma PostgreSQL. [Corrida][prueba confirmación correo portal] · [#117] |
| Confirmar el correo principal de una cuenta existente desde un enlace recibido | Inspeccionar y redimir el enlace por REST o reanudarlo tras iniciar sesión en el navegador. [cuentas] · [rutas web] · [rutas HTTP] | GlitchTip confirmó la principal con y sin sesión REST y reanudó el enlace en Chromium. [Corrida][prueba confirmación correo principal] | Ambas aplicaciones confirmaron direcciones principales en una PostgreSQL. Se verificaron identidad, dirección canónica, aislamiento, estado sin sesión y rechazo de enlaces consumidos. [Corrida][prueba confirmación correo principal] · [#125] |
| Agregar un correo secundario por REST y entregar su confirmación | Agregar un alias pendiente y recibir un enlace cuando SMTP esté configurado. [cuentas] · [rutas HTTP] | GlitchTip entregó un enlace verificable y conservó el alias pendiente con correo inactivo o un rechazo de SMTP. [Corrida][prueba alta correo REST] | Ambos servicios verificaron el enlace emitido por el otro sobre la misma PostgreSQL. Se probó entrega SMTP, duplicados, cuenta ajena y fallo de transporte. [Corrida][prueba alta correo REST] · [#118] |
| Reenviar por REST la confirmación de un correo secundario | Pedir otro enlace sin modificar la dirección de la cuenta. [cuentas] · [rutas HTTP] | GlitchTip devolvió 204, envió desde la cuenta autenticada y rechazó direcciones ajenas. [Corrida][prueba reenvío correo REST] | Se verificó el enlace reenviado por cada servicio en el otro, con la misma PostgreSQL. Correo inactivo, rechazo SMTP y cuenta ajena conservaron las filas originales. [Corrida][prueba reenvío correo REST] · [#119] |
| Agregar un correo secundario desde el perfil | Usar el formulario del perfil, ver la dirección pendiente y recibir el enlace con SMTP. [cuentas] · [rutas web] | Chromium agregó una dirección, la leyó tras recargar y rechazó un duplicado. El formulario siguió visible con correo inactivo. [Corrida][prueba alta correo portal] | Se verificó el formulario de ambos servicios, la dirección pendiente y la entrega sobre una misma PostgreSQL, con la cuenta ajena intacta. [Corrida][prueba alta correo portal] · [#120] |
| Reenviar la confirmación desde el perfil | Usar las acciones de un correo secundario pendiente y consultar el resultado de la entrega. [cuentas] · [rutas web] | Chromium reenvió por teclado y conservó la fila al recargar. Sin correo, el formulario siguió disponible y la referencia no emitió un mensaje. [Corrida][prueba reenvío correo portal] | Se verificaron ambas acciones y el intercambio de enlaces en una PostgreSQL. GoodSentry muestra el estado de entrega desactivada y conserva el alias. [Corrida][prueba reenvío correo portal] · [#121] |
| Reenviar la confirmación del correo principal por REST y desde el perfil | Pedir otro enlace para la dirección principal propia y ver el estado de entrega. [cuentas] · [rutas web] · [rutas HTTP] | GlitchTip devolvió 204 y Chromium mostró un botón directo en la principal pendiente. Con correo desactivado no hubo mensaje. [Corrida][prueba reenvío correo principal] | Cada aplicación redimió enlaces de la otra sobre una PostgreSQL. Se verificaron teclado, aislamiento, correo desactivado y rechazo de SMTP. [Corrida][prueba reenvío correo principal] · [#126] |
| Hacer principal un correo verificado por REST | Elegir una dirección verificada propia, conservar la cuenta y mantener una principal. [cuentas] · [rutas HTTP] | GlitchTip cambió la marca principal y conservó correo canónico, identidad y ambos accesos. [Corrida][prueba correo principal REST] | Se verificaron cambios y reintentos sobre una PostgreSQL, dos promociones concurrentes y rechazo de direcciones pendientes o ajenas. [Corrida][prueba correo principal REST] · [#123] |
| Hacer principal un correo verificado desde el perfil | Elegir una dirección secundaria verificada desde sus acciones y ver la nueva principal primero. [cuentas] · [rutas web] | Chromium verificó teclado, orden y persistencia tras recarga. [Corrida][prueba correo principal portal] | Se verificaron ambas aplicaciones en una PostgreSQL, el aislamiento y la principal visible dentro del límite del perfil. [Corrida][prueba correo principal portal] · [#124] |
| Cambiar por REST la contraseña de la cuenta autenticada | Verificar la contraseña actual, aplicar la política y continuar con la sesión iniciadora rotada. [rutas HTTP] · [cuentas] | GlitchTip aplicó cuatro validadores, rechazó el sexto intento por minuto y rotó la sesión. [Corrida][prueba cambio contraseña REST] | Ambas aplicaciones aceptaron la contraseña escrita por la otra sobre una PostgreSQL. Se verificaron token, identidad, sesión anterior y rechazo de credenciales previas. [Corrida][prueba cambio contraseña REST] · [#127] |
| Cambiar la contraseña existente desde el perfil | Completar contraseña actual, nueva y confirmación. Ver los errores de campo y el resultado del cambio. [rutas web] · [cuentas] | Chromium verificó discrepancia, error de contraseña actual, teclado y campos vacíos tras guardar. [Corrida][prueba cambio contraseña portal] | Ambos formularios escribieron credenciales que el otro servicio aceptó sobre una PostgreSQL. Se verificaron identidad, token, alcance y el formulario sin JavaScript de GoodSentry. [Corrida][prueba cambio contraseña portal] · [#128] |
| Leer y cambiar por REST la suscripción predeterminada de notificaciones | Consultar y guardar la preferencia global de la cuenta que aporta la credencial. [cuentas] · [rutas HTTP] | GlitchTip observó la cuenta autenticada, la prioridad del token y el valor predeterminado verdadero. [Corrida][prueba notificación predeterminada REST] | Ambas aplicaciones guardaron y leyeron la preferencia sobre una PostgreSQL. Se verificaron aislamiento, validación y conservación de los datos del perfil. [Corrida][prueba notificación predeterminada REST] · [#129] |
| Elegir los avisos predeterminados de proyectos desde el perfil | Abrir Notificaciones, seleccionar On u Off y ver la preferencia guardada. [rutas web] · [cuentas] | Chromium verificó menú, teclado, guardado directo y recarga. [Corrida][prueba notificación predeterminada portal] | Ambos servicios escribieron el ajuste sobre una PostgreSQL. Se verificaron selección, teclado, aislamiento, reintento y control de GoodSentry sin JavaScript. [Corrida][prueba notificación predeterminada portal] · [#130] |
| Listar por REST las excepciones propias de avisos por proyecto | Consultar las preferencias explícitas On y Off. La ausencia de una clave indica la preferencia heredada. [cuentas] · [rutas HTTP] | GlitchTip devolvió el mapa de cuenta, omitió el ajuste heredado y rechazó el selector ajeno. [Corrida][prueba excepciones de avisos REST] | GoodSentry y GlitchTip leyeron las mismas filas en una PostgreSQL. Se verificaron lista vacía, credencial, alcance y prioridad del token. [Corrida][prueba excepciones de avisos REST] · [#131] |
| Cambiar por REST las excepciones propias de avisos por proyecto | Seleccionar On, Off o Predeterminado para un proyecto accesible de la cuenta. [cuentas] · [rutas HTTP] | GlitchTip guardó ambos valores explícitos y retiró la fila al usar Predeterminado. [Corrida][prueba edición excepciones de avisos REST] | Ambos servicios escribieron y leyeron los cambios sobre una PostgreSQL. Se verificaron reintento, validación y alcance de cuenta y proyecto. [Corrida][prueba edición excepciones de avisos REST] · [#132] |
| Elegir avisos por proyecto desde el perfil de Notificaciones | Ver proyectos accesibles agrupados por organización y elegir Predeterminado, On u Off en cada fila. [rutas web] · [cuentas] | Chromium verificó agrupación, teclado, recarga y actualización de la etiqueta heredada. [Corrida][prueba excepciones de avisos portal] | Ambos servicios cambiaron preferencias sobre una PostgreSQL. Se comprobaron aislamiento, estado vacío, escritura y controles sin JavaScript. [Corrida][prueba excepciones de avisos portal] · [#133] |
| Tokens y permisos de API | Crear, listar y revocar tokens con scopes. Ejecutar lecturas autorizadas y comprobar límites de acceso con cuentas y proyectos de prueba. [tokens] · [API] | Creación y scope de lectura de eventos observados. [Corrida][prueba 7] | Alta, lectura, scopes y revocación verificados por REST y portal en el almacenamiento compartido. Evidencia por flujo abajo. |
| Listar tokens API de la cuenta por REST | Consultar los tokens de la sesión con sus fechas y scopes paginados. [tokens] | Dos cuentas aislaron sus tokens, una tercera devolvió lista vacía y sin sesión se obtuvo 401. [Corrida][prueba catálogo tokens de cuenta] | Se conservaron fechas, scopes, digests y cursores en la misma base en ambos sentidos. Se verificaron aislamiento, cierre de sesión y no-store. [Corrida][prueba catálogo tokens de cuenta] · [#101] |
| Crear tokens API de la cuenta por REST | La sesión de cuenta emite un token con scopes y etiqueta. [tokens] | GlitchTip devolvió 201 y el token leyó solo su proyecto. Los scopes inválidos y las etiquetas largas devolvieron 422. [Corrida][prueba alta tokens de cuenta] | Ambos servicios emitieron tokens visibles solo para su titular en la misma base. Se verificaron digests, límites de lectura y denegación sin sesión de cuenta. [Corrida][prueba alta tokens de cuenta] · [#102] |
| Revocar tokens API de la cuenta por REST | La sesión titular revoca un token por ID y deja de aceptarlo para acceso REST. [tokens] | GlitchTip devolvió 204 al titular, ocultó el token y devolvió 401 ante su uso posterior. Una sesión ajena obtuvo 404. [Corrida][prueba revocación tokens de cuenta] | Ambas revocaciones sobrevivieron el reemplazo en ambos sentidos. Dos solicitudes concurrentes dieron un 204 y un 404. El token de control conservó el mismo acceso. [Corrida][prueba revocación tokens de cuenta] · [#103] |
| Consultar y copiar tokens propios en el portal | Encontrar los tokens de la cuenta, revisar scopes y copiar un valor. [tokens] · [rutas web] | Chromium abrió el catálogo y copió el valor con el teclado. Otra cuenta vio el estado vacío. [Corrida][prueba portal tokens de cuenta] | Se verificaron navegación, paginación, copia por digest, aislamiento y cierre de sesión sobre la misma base. GoodSentry muestra el valor al elegir la fila. [Corrida][prueba portal tokens de cuenta] · [#104] |
| Crear un token propio en el portal | Introducir una etiqueta y seleccionar scopes, cancelar o crear y usar el token. [tokens] · [rutas web] | Chromium comprobó la selección total, la validación, la cancelación y el uso del token nuevo. [Corrida][prueba alta tokens portal] | Ambos navegadores emitieron un token de lectura sobre la misma base. Se verificaron teclado, aislamiento, digests y uso en el proyecto en ambos sentidos. [Corrida][prueba alta tokens portal] · [#105] |
| Confirmar y revocar un token propio en el portal | Revisar el token elegido, cancelar sin mutar o confirmar su retiro. [tokens] · [rutas web] | Chromium comprobó cancelación, confirmación por teclado y retiro de acceso con el token elegido. [Corrida][prueba revocación tokens portal] | Se verificaron los dos retiros en la misma base, alcance de cuenta, repetición y un token de control intacto. [Corrida][prueba revocación tokens portal] · [#106] |
| Inicio de sesión con proveedor | Configurar un proveedor OAuth/OIDC de instancia o de organización, iniciar sesión y respetar la política de alta. [Instalación] · [notas] · [organizaciones] | Pendiente | Pendiente |
| Organizaciones | Crear, seleccionar, editar y administrar una organización. Consultar recursos bajo el alcance de la organización. [Inicio] · [organizaciones] | Creación y catálogo de organizaciones observados. [Corrida][prueba 7] · [Corrida][prueba catálogo organizaciones] | Parcial. El catálogo, el detalle y la creación por REST, y la creación de la primera organización desde el portal, están verificados abajo. La selección desde el panel muestra la organización nueva con su estado vacío. Verificado el cambio de nombre visible por REST y desde el navegador. Pendientes los demás flujos de administración. |
| Crear la primera organización desde el portal | Entrar al formulario, volver tras iniciar sesión y crear por teclado la nueva organización. [rutas web] · [organizaciones] | Chromium verificó la reanudación, el foco, la creación y la organización seleccionada sin proyectos. En modo cerrado, la segunda solicitud recibió 403 y quedó en el formulario. [Corrida][prueba crear organización portal] | GoodSentry seleccionó la nueva organización, conservó el borrador cuando se rechazó la segunda solicitud y aisló el espacio de las otras cuentas. GlitchTip mostró la organización y su propietario al volver sobre la misma PostgreSQL y URL. [Corrida][prueba crear organización portal] · [#170] |
| Crear una organización por REST | Crear la primera organización o una adicional si la política lo permite y asignar al creador como propietario. [organizaciones] | GlitchTip permitió la primera creación y la del superusuario en modo cerrado. Con el registro de organizaciones habilitado, aceptó un token de escritura y devolvió un slug único. [Corrida][prueba crear organización] | Las cuentas leyeron los registros del otro servicio sobre una PostgreSQL y URL. Se verificaron la pertenencia, el propietario, el acceso de escritura y los equipos y proyectos inicialmente vacíos. [Corrida][prueba crear organización] · [#169] |
| Catálogo REST de organizaciones de la cuenta | Consultar las organizaciones activas de la sesión o del token y navegar por nombre. [organizaciones] | GlitchTip devolvió los documentos de cada miembro, un arreglo vacío para la cuenta nueva, resultados paginados y rechazo para un token de proyectos. [Corrida][prueba catálogo organizaciones] | Los documentos, alcances, recuentos y cursores coincidieron al alternar sobre una PostgreSQL y URL. Se verificaron las tres autorizaciones de organización y la prioridad del token autenticado. [Corrida][prueba catálogo organizaciones] · [#168] |
| Detalle REST de una organización | Consultar por slug o ID los metadatos y los equipos y proyectos activos de la organización, con sus vínculos y pertenencia efectiva. [API detalle organización] | GlitchTip devolvió documentos por sesión o token, con diferencias de acceso y pertenencia por rol. Rechazó un token sin alcance efectivo y una cuenta ajena. [Corrida][prueba detalle organización] | GoodSentry verificó los cuatro roles y los alcances efectivos, y leyó los mismos metadatos, equipos y proyectos. Al volver, GlitchTip leyó la organización anterior y la creada por GoodSentry sobre la misma PostgreSQL y URL. [Corrida][prueba detalle organización] · [#189] |
| Cambiar por REST el nombre visible de una organización | Guardar el nombre desde una sesión o un token con alcance de escritura y conservar slug, ID, equipos, proyectos y DSN. [API editar nombre organización] | GlitchTip cambió el nombre y mostró el valor en el detalle y catálogo. Rechazó nombres ausentes o de más de 200 caracteres y solicitudes sin alcance efectivo. [Corrida][prueba editar nombre REST] | GoodSentry verificó el cambio por owner, manager y token de escritura. GlitchTip leyó y restauró el nombre sobre la misma PostgreSQL, URL y DSN. [Corrida][prueba editar nombre REST] · [#190] |
| Cambiar el nombre de la organización desde el navegador | Abrir General settings, consultar los recuentos y guardar un nombre autorizado sin cambiar la URL. [formulario nombre organización] | Chromium guardó y recargó el nombre con los mismos proyecto, equipo y organización. Un miembro regular vio el nombre en modo lectura. [Corrida][prueba editar nombre navegador] | GoodSentry verificó guardado por teclado, alcance y cambios de rol, y leyó el nombre al recargar. GlitchTip volvió a leerlo con la misma PostgreSQL, URL y DSN. [Corrida][prueba editar nombre navegador] · [#191] |
| Miembros y roles | Invitar, aceptar, listar y retirar miembros, modificar permisos y transferir la propiedad. [notas] · [organizaciones] | GlitchTip expuso integrantes, invitaciones pendientes, roles y propietario principal por REST. [Corrida][prueba catálogo miembros organización] | Parcial. Catálogo y detalle por REST y desde el navegador, y catálogo REST por equipo verificados abajo. Verificada la aceptación REST y desde el navegador de una invitación pendiente para una cuenta existente. Verificada la emisión por REST, con enlace para copiar o envío SMTP, y por navegador con SMTP para una cuenta existente. Verificado el cambio de rol por REST y desde el navegador. Pendientes el envío múltiple, la aceptación con alta, la edición de equipos, el retiro y la transferencia. |
| Catálogo REST de miembros de una organización | Consultar miembros ligados y pendientes por slug o ID, con sus roles y propietario principal. [API de miembros] | Se observaron el orden descendente por creación, estado vacío, ausencia de enlace de invitación, alcance efectivo y ambos cursores. [Corrida][prueba catálogo miembros organización] | Ambas aplicaciones devolvieron los mismos documentos y continuaron los cursores emitidos por la otra sobre una PostgreSQL y URL. Se verificaron sesión, tokens, roles, acceso a organizaciones y la distinción entre rol y propietario principal. [Corrida][prueba catálogo miembros organización] · [#177] |
| Consultar el catálogo de miembros desde el navegador | Abrir los miembros de la organización y distinguir integrantes, pendientes, roles y propietario principal. [formulario catálogo miembros] | Chromium mostró las filas y etiquetas al propietario y al miembro regular, con aislamiento para una cuenta externa. [Corrida][prueba catálogo miembros navegador] | GoodSentry mantuvo los mismos datos, agregó navegación por teclado y conservó el enlace al panel de la organización. GlitchTip volvió a leer la pertenencia sobre una PostgreSQL y URL. [Corrida][prueba catálogo miembros navegador] · [#184] |
| Detalle REST de un miembro de organización | Consultar una pertenencia ligada o pendiente con los slugs de sus equipos. [API de detalle de miembro] | GlitchTip devolvió equipos, usuario ligado o nulo, y errores distintos por alcance de token, organización o miembro. [Corrida][prueba detalle miembro organización] | Se compararon los documentos y los estados de autorización sobre una PostgreSQL y URL. Los equipos y la identidad permanecieron al alternar entre servicios. [Corrida][prueba detalle miembro organización] · [#178] |
| Consultar el detalle de un miembro desde el navegador | Abrir una fila, consultar rol, fecha, estado y equipos, y volver al catálogo. [detalle de miembro en navegador] | Chromium abrió miembros ligados y pendientes y mostró la fecha, rol, equipo asignado o estado sin equipos. [Corrida][prueba detalle miembro navegador] | GoodSentry verificó apertura y vuelta por teclado, propietario principal, pertenencia pendiente y aislamiento entre organizaciones. GlitchTip volvió a leer los mismos documentos y equipos sobre una PostgreSQL y URL. [Corrida][prueba detalle miembro navegador] · [#185] |
| Catálogo REST de miembros por equipo | Consultar miembros ligados y pendientes asignados al equipo, con los alcances de miembro. [API de miembros por equipo] | GlitchTip filtró equipos por organización, devolvió catálogos vacíos y navegó en ambos sentidos por creación. [Corrida][prueba catálogo miembros equipo] | Ambos servicios devolvieron los mismos documentos con los mismos vínculos y procesaron sus respectivos cursores sobre una PostgreSQL y URL. Se verificaron equipo alterno, mismo slug en otra organización y autorización efectiva. [Corrida][prueba catálogo miembros equipo] · [#179] |
| Aceptar por REST una invitación existente | Consultar un enlace legítimo y aceptar como su destinatario con una sesión de una cuenta ya registrada. [API de aceptación de invitación] | GlitchTip mostró la pertenencia pendiente y conservó el ID, rol y equipo al aceptar con la sesión del destinatario. [Corrida][prueba aceptar invitación existente] | GoodSentry leyó la pertenencia histórica, aceptó la nueva y GlitchTip leyó ambas en la misma PostgreSQL y URL. GoodSentry vincula el enlace pendiente al correo canónico del destinatario y exige un solo uso. [Corrida][prueba aceptar invitación existente] · [#180] |
| Aceptar desde el navegador una invitación con cuenta existente | Abrir el enlace legítimo, iniciar sesión, reanudar la invitación y abrir la organización. [rutas web] · [formulario de invitación] | Chromium siguió el enlace, volvió luego de iniciar sesión y verificó aceptación por teclado, identidad, rol y equipo. [Corrida][prueba invitación existente navegador] | GoodSentry conservó la credencial en una cookie temporal y abrió la nueva organización. GlitchTip volvió a leer la misma pertenencia sobre una PostgreSQL y URL. [Corrida][prueba invitación existente navegador] · [#181] |
| Emitir por REST un enlace de invitación para una cuenta existente | Crear o reemitir un enlace para copiar, asignar rol y añadir equipos sin usar correo. [API emitir invitación] | GlitchTip emitió con correo y registro cerrados, conservó la pertenencia al reemitir y permitió aceptar como el destinatario existente. [Corrida][prueba emitir enlace de invitación] | Ambos servicios aceptaron el enlace del otro sobre una PostgreSQL y URL. Se verificaron alcances, límite del rol, ID estable, equipos y reintentos. [Corrida][prueba emitir enlace de invitación] · [#182] |
| Entregar por SMTP una invitación para una cuenta existente | Enviar el enlace al destinatario existente y conservar el enlace y la pertenencia ante rechazo del relay. [API emitir invitación] · [correo de invitación] | GlitchTip emitió y entregó el enlace. Con la verificación de invitante habilitada, un invitante sin correo verificado recibió 403. [Corrida][prueba SMTP de invitación] | GoodSentry entregó al destinatario, mantuvo el estado pendiente ante rechazo y preservó la opción de copiar. Ambas aplicaciones aceptaron el enlace entregado por la otra sobre una PostgreSQL y URL. [Corrida][prueba SMTP de invitación] · [#183] |
| Enviar desde el navegador una invitación para una cuenta existente | Abrir la invitación desde el catálogo, elegir rol y equipo, y enviar el enlace. [formulario emitir invitación] | Chromium devolvió al catálogo con un miembro pendiente. El relay local entregó el enlace y la cuenta prevista lo aceptó. [Corrida][prueba emitir invitación navegador] | GoodSentry envió una sola invitación, preservó el enlace pendiente ante rechazo de SMTP y comprobó el alcance del formulario. GlitchTip volvió a la misma PostgreSQL y URL y abrió el mismo miembro con rol y equipo. [Corrida][prueba emitir invitación navegador] · [#186] |
| Cambiar por REST el rol de un miembro de organización | Cambiar el rol dentro del alcance del actor y conservar la pertenencia y los equipos. [API cambiar rol] | GlitchTip cambió el rol por sesión y token de escritura, conservó el equipo y rechazó la pérdida del último Owner. [Corrida][prueba cambiar rol REST] | GoodSentry verificó roles y alcances, conservó el propietario principal y protegió el último Owner activo y vinculado. GlitchTip leyó y volvió a cambiar el rol sobre la misma PostgreSQL y URL. [Corrida][prueba cambiar rol REST] · [#187] |
| Cambiar el rol de un miembro desde el navegador | Elegir y guardar un rol permitido en el detalle y ver el rol vigente al recargar. [detalle de miembro en navegador] | Chromium abrió el detalle, guardó por teclado y comprobó el rol y equipo después de recargar. [Corrida][prueba cambiar rol navegador] | GoodSentry verificó el guardado, la lectura sin permiso de edición y la protección del último Owner. GlitchTip volvió a leer el mismo miembro y equipo con el rol guardado sobre una PostgreSQL y URL. [Corrida][prueba cambiar rol navegador] · [#188] |
| Equipos | Crear equipos, gestionar pertenencia, asignar proyectos y verificar visibilidad por rol. [rutas web] · [equipos] | Creación observada. [Corrida][prueba 7] | Parcial. Verificados el catálogo y el alta por REST y desde el navegador, y el detalle por REST, incluida la pertenencia del creador y el primer proyecto por REST. También se verificaron las vistas de miembros y proyectos del equipo. Verificado el cambio del slug por REST y desde el navegador. Verificadas la incorporación y la baja de miembros por REST. Verificadas la incorporación propia y la salida desde el catálogo y la lista de miembros en el navegador. Verificadas la incorporación y la baja delegadas desde el navegador. Pendientes otros cambios de equipos. |
| Catálogo REST de equipos de una organización | Consultar equipos, pertenencia y proyectos activos por slug o ID con sesión o token, y continuar con cursores. [API catálogo equipos organización] | GlitchTip devolvió recuentos, vínculos, estados vacíos para cuentas ajenas y enlaces en ambas direcciones. [Corrida][prueba catálogo equipos organización] | Las dos aplicaciones continuaron el cursor de la otra sobre una PostgreSQL y URL. GoodSentry usa la pertenencia efectiva del proyecto del detalle de organización. GlitchTip leyó un proyecto agregado por GoodSentry a un equipo existente. [Corrida][prueba catálogo equipos organización] · [#192] |
| Consultar los equipos de una organización desde el navegador | Abrir Teams, distinguir equipos propios y otros, consultar recuentos y navegar entre páginas. [formulario catálogo equipos] | Chromium mostró agrupación, miembros y proyectos para propietario y miembro, y el estado sin equipos. [Corrida][prueba catálogo equipos navegador] | GoodSentry verificó navegación por teclado, recuentos, páginas y aislamiento. GlitchTip volvió a leer los equipos y vínculos originales sobre la misma PostgreSQL y URL. [Corrida][prueba catálogo equipos navegador] · [#194] |
| Detalle REST de un equipo | Consultar los datos, la pertenencia del usuario, el recuento de miembros y los proyectos activos de un equipo por slug o ID de organización. [API detalle equipo] | GlitchTip devolvió el detalle por sesión y alcances de equipo. Un alcance de organización solo no dio acceso. [Corrida][prueba detalle equipo REST] | GoodSentry verificó el alcance efectivo, los estados de equipo u organización ausentes y los proyectos vinculados. Conserva la pertenencia efectiva del catálogo de equipos. GlitchTip leyó el equipo que GoodSentry creó y su pertenencia sobre la misma PostgreSQL y URL. [Corrida][prueba detalle equipo REST] · [#196] |
| Consultar desde el navegador los miembros de un equipo | Abrir un equipo en Teams, consultar los miembros y sus roles, seguir el enlace al detalle de un miembro y volver al catálogo. [vista de miembros de equipo] | Chromium abrió equipos propios y otros, mostró los miembros de cada equipo y abrió el detalle de un integrante. [Corrida][prueba miembros equipo navegador] | GoodSentry verificó los vínculos, la navegación por teclado y el alcance de organización. GlitchTip volvió a leer las mismas pertenencias sobre la misma PostgreSQL y URL. [Corrida][prueba miembros equipo navegador] · [#197] |
| Consultar desde el navegador los proyectos de un equipo | Abrir Projects en un equipo, consultar proyectos activos y abrir sus incidencias. [vista de proyectos de equipo] | Chromium abrió Projects por teclado, comprobó el filtro por equipo, el orden por nombre, el destino y el estado vacío. [Corrida][prueba proyectos equipo navegador] | GoodSentry verificó los vínculos con la vista existente de proyectos, la navegación, el estado vacío y el alcance. GlitchTip volvió a leer los mismos proyectos y vínculos sobre la misma PostgreSQL y URL. [Corrida][prueba proyectos equipo navegador] · [#198] |
| Añadir un proyecto desde la pestaña Projects del equipo | Elegir un proyecto activo de la misma organización que aún no pertenezca al equipo, añadirlo y volver a Projects del equipo con el nuevo vínculo. [formulario añadir proyecto equipo] | Chromium observó la selección requerida, POST 201, el nuevo vínculo junto al original y el estado sin opciones. [prueba añadir proyecto equipo] | GoodSentry verificó alcance de Manager/Owner, exclusión de proyectos ajenos y ya vinculados, cambio de rol, reintento sin duplicación y reemplazo con los mismos proyectos, claves y DSN. [prueba añadir proyecto equipo] |
| Crear por REST un equipo en una organización | Crear con sesión o token de escritura efectivo, conservar el slug y vincular al creador como primer miembro. [API crear equipo organización] | GlitchTip conservó mayúsculas, agregó al creador y mostró el equipo sin proyectos. Una solicitud duplicada dejó un equipo. [Corrida][prueba crear equipo REST] | GoodSentry verificó alta por owner y Admin, y un proyecto posterior con su DSN. Las solicitudes duplicadas reciben 409. GlitchTip leyó los equipos nuevos y anteriores, pertenencias y proyecto sobre la misma PostgreSQL, URL y DSN. [Corrida][prueba crear equipo REST] · [#193] |
| Añadir por REST un miembro a un equipo | Un miembro puede unirse a un equipo en una organización con pertenencia abierta. Un Admin del equipo o un Manager puede asignar a otro integrante. [API añadir miembro equipo] | GlitchTip aplicó los alcances, roles y pertenencia del actor. Los reintentos conservaron un solo vínculo. [Corrida][prueba añadir miembro equipo REST] | GoodSentry verificó el alta propia y delegada, invitaciones pendientes, límites de organización y el DSN. La respuesta usa la pertenencia y el recuento posteriores al alta. GlitchTip leyó las mismas relaciones sobre la misma PostgreSQL, URL y DSN. [Corrida][prueba añadir miembro equipo REST] · [#201] |
| Unirse a un equipo desde el navegador | Elegir Join team en el catálogo, verificar que el equipo pasa a Your teams y abrir su lista de miembros. [catálogo equipos unirse] | Chromium se unió por teclado. El recuento y el grupo se actualizaron al recargar. Una organización cerrada ocultó el control a un miembro regular. [Corrida][prueba unirse equipo navegador] | GoodSentry verificó la visibilidad, el alcance al guardar, el cambio de grupo y el recuento. GlitchTip volvió a leer el mismo vínculo y DSN sobre la misma PostgreSQL y URL. [Corrida][prueba unirse equipo navegador] · [#203] |
| Retirar por REST un miembro de un equipo | Salir de un equipo con pertenencia abierta o retirar a otro integrante según el rol y la pertenencia del actor. [API retirar miembro equipo] | GlitchTip aplicó el alcance y los roles. Un reintento conservó la baja del vínculo. [Corrida][prueba retirar miembro equipo REST] | GoodSentry verificó la salida propia, la baja delegada, el alcance y el recuento posterior. GlitchTip leyó las mismas bajas y conservó las pertenencias de organización y el DSN sobre la misma PostgreSQL y URL. [Corrida][prueba retirar miembro equipo REST] · [#202] |
| Añadir desde el navegador otro miembro a un equipo | Abrir Members, elegir una pertenencia de la organización que aún no esté en el equipo y agregarla. [formulario añadir miembro equipo] | Chromium seleccionó una invitación pendiente, la añadió y leyó el vínculo al recargar. Un Member regular no vio el control. [Corrida][prueba añadir miembro equipo navegador] | GoodSentry verificó la selección, los límites por rol, el alcance de la organización y la nueva fila. GlitchTip leyó las mismas relaciones sobre la misma PostgreSQL, URL y DSN. [Corrida][prueba añadir miembro equipo navegador] · [#205] |
| Retirar desde el navegador otro miembro de un equipo | Abrir Remove para un integrante del equipo, cancelar o confirmar y conservar su pertenencia a la organización. [confirmación retirar miembro equipo] | Chromium canceló sin cambios y confirmó la retirada de una invitación pendiente del equipo. La invitación quedó en la organización. [Corrida][prueba retirar miembro equipo navegador] | GoodSentry verificó el alcance, la confirmación y la baja del vínculo. GlitchTip leyó las mismas pertenencias, el proyecto y el DSN sobre la misma PostgreSQL y URL. [Corrida][prueba retirar miembro equipo navegador] · [#206] |
| Salir de un equipo desde el navegador | Abrir la confirmación de Leave team en el catálogo, cancelar o guardar y volver al equipo. [confirmación de salida de equipo] | Chromium canceló sin cambios, confirmó por teclado y vio el nuevo grupo y recuento al recargar. [Corrida][prueba salir equipo navegador] | GoodSentry verificó la confirmación, el alcance actual y el cambio de grupo en el mismo catálogo. GlitchTip leyó la salida y conservó la organización, el proyecto y el DSN sobre la misma PostgreSQL y URL. [Corrida][prueba salir equipo navegador] · [#204] |
| Salir de un equipo desde su lista de miembros | Abrir Leave en la fila propia, cancelar o confirmar y volver a Members. [confirmación de salida en lista] | Chromium canceló y confirmó por teclado. El propietario conservó su pertenencia de organización y un Member regular no vio Leave en la lista. [Corrida][prueba salir desde lista] | GoodSentry verificó el rol al guardar, la navegación, la desaparición de la fila y el DSN. GlitchTip leyó la salida en la misma PostgreSQL y URL. [Corrida][prueba salir desde lista] · [#207] |
| Renombrar por REST un equipo | Cambiar el slug con alcance efectivo de escritura y conservar su ID, sus miembros, sus proyectos y el DSN. [API renombrar equipo] | GlitchTip conservó mayúsculas, relaciones y claves al renombrar desde una sesión o token. Rechazó un slug ya ocupado sin cambiar el equipo. [Corrida][prueba renombrar equipo REST] | GoodSentry verificó el alcance, la validación y el cambio por sesión y por token. Devuelve 409 para un conflicto. GlitchTip leyó y restauró el slug en la misma PostgreSQL, URL y DSN. [Corrida][prueba renombrar equipo REST] · [#199] |
| Eliminar por REST un equipo | Eliminar el equipo elegido con alcance efectivo team:admin, preservar los miembros de la organización, los proyectos y sus DSN. [API eliminar equipo] | GlitchTip devolvió 204, 404 al repetir y 403 por rol o alcance insuficiente. Desvinculó miembros y proyectos y dejó incidencias sin asignación de equipo. [prueba eliminar equipo] | Verificado por REST y por reemplazo en la misma base, URL y DSN. La confirmación desde el navegador se verifica abajo. [prueba eliminar equipo] |
| Eliminar un equipo desde Settings | Revisar la eliminación de un equipo propio de la organización, cancelar o confirmar y volver a Teams con los proyectos y miembros existentes. [confirmación borrar equipo] | Chromium observó cancelación y 204 al confirmar. El rol Member carece del control. [prueba borrar equipo navegador] | GoodSentry comprobó el rol vigente y la identidad del equipo confirmado y conservó proyectos, claves, DSN y miembros. [prueba borrar equipo navegador] |
| Cambiar el slug de un equipo desde el navegador | Abrir Settings, editar el slug según el rol y volver al equipo con el nuevo nombre. [formulario slug de equipo] | Chromium bloqueó el valor inválido, guardó conservando mayúsculas y abrió Settings con la ruta nueva. Un miembro regular vio el slug de solo lectura. [Corrida][prueba renombrar equipo navegador] | GoodSentry verificó el formulario, el conflicto, la autorización al guardar y los nuevos enlaces a miembros y proyectos. GlitchTip leyó el mismo equipo, clave y DSN sobre la misma PostgreSQL y URL. [Corrida][prueba renombrar equipo navegador] · [#200] |
| Crear un equipo desde el navegador | Abrir New team, cancelar o guardar el slug por teclado y volver al catálogo. [formulario crear equipo] | Chromium canceló, guardó un equipo con su creador y conservó las mayúsculas. Los espacios introducidos se volvieron guiones. [Corrida][prueba crear equipo navegador] | GoodSentry verificó el alta, la recarga, la validación, el conflicto y el alcance. GlitchTip leyó el mismo equipo y su creador sobre la misma PostgreSQL y URL. [Corrida][prueba crear equipo navegador] · [#195] |
| Alta de proyecto | Crear en un equipo existente, elegir nombre, slug y plataforma, consultar su DSN y enviar un primer error. [Inicio] · [proyectos] | Creación y DSN observados. [Corrida][prueba 7] | Alta nativa y en base compartida verificadas. GlitchTip leyó el proyecto, su equipo, el mismo DSN y el primer error. [Corrida][prueba alta] |
| Alta REST de proyecto en un equipo | Crear con project:write o project:admin, generar slug por nombre y entregar una clave inicial. [proyectos] | Roles, slugs generados y colisiones, plataforma y tasa observados. [Corrida][prueba alta REST de proyecto] | Ambos servicios leyeron los proyectos, equipos y eventos del otro usando sus DSN originales. GoodSentry valida tasas de 0 a 100 al crear. [Corrida][prueba alta REST de proyecto] · [#95] |
| Administración de proyectos | Listar, editar metadatos y vínculos de equipo y dar de baja un proyecto. [proyectos] · [rutas web] | Lecturas y cambios REST observados en los flujos siguientes. | Alta, catálogos, metadatos, equipos y baja lógica verificados por REST. Se verificaron edición de nombre y plataforma, vínculos y desvínculos en el portal. La confirmación de baja usa almacenamiento compartido y la cola PostgreSQL fijada. [#37] |
| Baja lógica REST de proyecto | Marcar un proyecto con project:admin, ocultarlo y retirar su DSN. Completar limpieza al volver a GlitchTip. [proyectos] | 204, repetición 404, catálogos y retiro de DSN después de limpieza observados. [Corrida][prueba baja proyecto] | GoodSentry ocultó el proyecto y rechazó su DSN. GlitchTip completó la solicitud de limpieza sobre la misma base. El control conservó DSN y eventos. [Corrida][prueba baja proyecto] · [#96] |
| Confirmar baja de proyecto en el portal compartido | Revisar la baja en configuración, poder cancelar y confirmar el proyecto elegido con permiso de administración. [rutas web] · [proyectos] | Chromium comprobó cancelación, confirmación y retorno al catálogo. Tras limpiar, se rechazó el DSN retirado. [Corrida][prueba baja portal] | Confirmación por teclado, rol, alcance y retiro en almacenamiento compartido verificados. GlitchTip completó la limpieza al regresar. El control conservó DSN y eventos. [Corrida][prueba baja portal] · [#100] |
| Detalle REST del proyecto | Consultar el documento del proyecto y su organización con el alcance de proyecto. [proyectos] | Primera ocurrencia presente o nula, tasas, anonimización IP, pausa y pertenencia efectiva al equipo observadas. [Corrida][prueba detalle proyecto] | Los documentos completos y la separación de organización, proyecto y rol se verificaron al alternar sobre la misma base. [Corrida][prueba detalle proyecto] · [#87] |
| Edición REST de metadatos del proyecto | Actualizar nombre, slug, plataforma y tasa con un token y rol de escritura. Mantener ID, DSN y primera ocurrencia. [proyectos] | Se observaron nombre requerido, opciones omitidas, slugs generados y pausa en la ingesta. [Corrida][prueba edición proyecto] | Ambos servicios leyeron los cambios y los eventos previos. El DSN original volvió a recibir capturas al restablecer la tasa, tras vencer la caché de GlitchTip cuando aplicó. [Corrida][prueba edición proyecto] · [#88] |
| Editar metadatos de proyecto en el portal | Abrir la configuración general y guardar nombre y plataforma con permisos de operador. Conservar el proyecto y su DSN. [rutas web] · [proyectos] | Cambios y recarga comprobados en Chromium de GlitchTip, con el mismo ID, slug, DSN y evento. [Corrida][prueba metadatos portal] | Portal nativo y reemplazo compartido verificados. Se comprobaron teclado, validación, cuenta de lectura y continuidad del DSN y eventos. [Corrida][prueba metadatos portal] · [#97] |
| Vincular un equipo a un proyecto por REST | Asociar un equipo existente en la misma organización con org:write y rol de manager u owner. [equipos] | HTTP 201 con la lista de equipos, incluso tras reintentar. Un equipo fuera de la organización devolvió 404. [Corrida][prueba vínculo de equipo] | Ambos servicios conservaron una sola relación por equipo, reflejaron la pertenencia y leyeron los vínculos y capturas del otro sobre la misma base y el DSN original. [Corrida][prueba vínculo de equipo] · [#89] |
| Vincular un equipo existente en el portal | Elegir un equipo disponible de la organización y asociarlo al proyecto como operador autorizado. [rutas web] · [equipos] | Chromium mostró el proyecto en el equipo tras guardar y recargar. [Corrida][prueba vínculo equipo portal] | Chromium, modo nativo y reemplazo compartido verificados. Un equipo ajeno se rechazó y un reintento conservó una sola relación y el mismo DSN. [Corrida][prueba vínculo equipo portal] · [#98] |
| Desvincular un equipo de un proyecto por REST | Quitar un equipo con org:write y rol de manager u owner. Conservar el proyecto y su clave al retirar el último equipo. [equipos] | HTTP 200 con los equipos restantes y 404 al repetir. Lista vacía y pertenencia actualizada al quitar el último vínculo. [Corrida][prueba desvincular equipo] | Ambos servicios observaron las bajas, conservaron el DSN y leyeron los eventos anterior y nuevo sobre la misma base. [Corrida][prueba desvincular equipo] · [#90] |
| Desvincular un equipo en el portal | Confirmar o cancelar desde la lista del proyecto. Quitar incluso el último vínculo conservando proyecto y clave. [rutas web] · [equipos] | Chromium comprobó cancelación y confirmación y el DSN original permaneció operativo. [Corrida][prueba desvincular equipo portal] | Chromium, cuentas limitadas, modo nativo y reemplazo compartido verificados. Al quitar el último equipo se conservó el DSN y ambos servicios leyeron las ocurrencias. [Corrida][prueba desvincular equipo portal] · [#99] |
| Catálogo REST de equipos de un proyecto | Listar los equipos por creación, con pertenencia del usuario, recuento de miembros y cursores, según token y rol. [equipos] | Documentos, límites de alcance y enlaces observados. La lista conserva el equipo de un proyecto marcado como eliminado mientras exista el vínculo. [Corrida][prueba catálogo equipos proyecto] | Ambos servicios devolvieron los mismos equipos y totales y siguieron los cursores del otro para fechas distintas. Se verificaron las listas vacías y el estado previo a la limpieza. [Corrida][prueba catálogo equipos proyecto] · [#91] |
| Catálogo REST de proyectos de un equipo | Listar los proyectos activos de un equipo por nombre mediante project:read. Incluir pertenencia efectiva, totales y enlaces. [proyectos] | Documentos completos, alcance y cursores por nombre observados. La pertenencia considera todos los equipos del proyecto. [Corrida][prueba catálogo proyectos equipo] | Ambos servicios devolvieron los mismos proyectos, probaron el aislamiento de organizaciones y siguieron los cursores del otro con nombres distintos. [Corrida][prueba catálogo proyectos equipo] · [#92] |
| Catálogo REST de proyectos de una organización | Consultar proyectos activos y sus equipos con project:read. Aplicar team: y !team: y conservar los filtros al paginar por nombre. [proyectos] | Se observaron filtros acumulados, pertenencia efectiva, aislamiento y cursores. [Corrida][prueba catálogo proyectos organización] | Los dos servicios devolvieron los mismos proyectos y vínculos. Intercambiaron los cursores con filtros para nombres distintos y preservaron totales. [Corrida][prueba catálogo proyectos organización] · [#93] |
| Catálogo REST de proyectos de una cuenta | Consultar proyectos activos de las organizaciones del usuario con project:read y documentos de organización. [proyectos] | Dos organizaciones por cuenta, recuentos y cursores por nombre observados. [Corrida][prueba catálogo proyectos cuenta] | Ambos servicios devolvieron los mismos documentos, aislaron dos cuentas e intercambiaron cursores para nombres distintos. El gestor fijado filtra organizaciones eliminadas. La transición de limpieza queda pendiente de prueba. [Corrida][prueba catálogo proyectos cuenta] · [#94] · [#35] |
| Claves y DSN | Listar claves, consultar cada DSN, crear una clave adicional y revocar la anterior después de una transición con ambas activas. [proyectos] | Listado, solapamiento y revocación observados. [Corrida][prueba claves] | Rotación verificada en modo nativo y sobre la misma base. GlitchTip leyó las claves activas y las ocurrencias tras el regreso. [Corrida][prueba claves] · [#36] |
| Detalle REST de clave de proyecto | Consultar el DSN, URL CSP, UUID y rateLimit de una clave existente con un token de proyecto. [proyectos] | Se observaron metadatos guardados, valor nulo y el alcance combinado del token y el rol. [Corrida][prueba detalle clave] | Ambos servicios devolvieron el mismo documento sobre la misma base. Se verificó separación de proyecto y organización y el rechazo por alcance. [Corrida][prueba detalle clave] · [#83] |
| Alta REST de clave de proyecto | Crear una clave con alcance de escritura y guardar los metadatos opcionales de cuota. Usar su DSN para recibir una ocurrencia. [proyectos] · [ingesta] | Se observó la creación con cuota y con valor nulo. La referencia admitió tres capturas con un recuento guardado de dos. [Corrida][prueba alta clave REST] | Ambos servicios leyeron las claves y capturas sobre la misma base. Se verificaron el recuento exacto y el rechazo de permisos insuficientes. [Corrida][prueba alta clave REST] · [#84] |
| Catálogo REST de claves de proyecto | Enumerar claves por fecha de creación con alcance de organización y proyecto y navegar con cursores. [proyectos] | Orden, total, parámetros y enlaces en ambos sentidos observados. [Corrida][prueba catálogo de claves] | Ambos servicios devolvieron los mismos documentos y continuaron los cursores del otro para fechas distintas. [Corrida][prueba catálogo de claves] · [#85] |
| Revocación REST de clave de proyecto | Revocar una clave con project:admin y el rol correspondiente. Conservar las ocurrencias existentes y el resto de claves. [proyectos] · [ingesta] | 204 en la revocación, 404 al repetirla y 401 al usar el DSN revocado. [Corrida][prueba revocación REST] | Ambos servicios leyeron el catálogo final y los mismos IDs históricos. La clave de control siguió operativa tras alternar. [Corrida][prueba revocación REST] · [#86] |
| Entornos de proyecto | Registrar el entorno recibido del SDK, consultarlo en el evento y gestionar las vistas visible, oculta y completa del proyecto. [entornos] · [notas] | Entorno del SDK, vistas y cambio de visibilidad observados. [Corrida][prueba entornos] | Verificado en modo nativo y en ambos sentidos sobre la misma base, con un segundo proyecto como control. [Corrida][prueba entornos] · [#38] |
| Entornos de organización | Consultar el catálogo y su visibilidad en la organización. [entornos] | Pendiente | Pendiente · [#35] |

## Errores y diagnóstico

| Flujo | Comportamiento y fuente | Referencia | GoodSentry |
| --- | --- | --- | --- |
| Error de backend con SDK | Enviar una excepción con un DSN. Localizar el issue y leer el ID, mensaje y stack de la ocurrencia en su proyecto. [Errores] · [ingesta] · [eventos] | Sentry Go v0.50.0 y lectura autenticada observados. [Corrida][prueba 7] | Mismo SDK, URL, DSN y base verificados en ambos sentidos. [Reemplazo][reemplazo SDK] · [#6] histórico. |
| Errores de navegador y mensajes | Capturar errores del navegador y mensajes del SDK, incluidos datos de contexto y breadcrumbs. [Errores] · [ingesta] · [eventos] | Chromium y Sentry Browser 11.7.0 observados. [Corrida][prueba navegador] | Excepción, mensaje, contexto y breadcrumbs verificados en modo nativo y al alternar sobre la misma base. [Corrida][prueba navegador] |
| Ingesta por envelope | Recibir errores mediante envelope y atribuir al proyecto identificado por el DSN. [ingesta] · [proyectos] | Envelope de excepción Go observado. [Corrida][prueba 7] | Envelope y separación de dos proyectos verificados. [Reemplazo][reemplazo SDK] |
| Tags explícitos del SDK | Conservar tags de la ocurrencia y depurarlos con la política efectiva antes de indexarlos. [ingesta] · [configuración de instancia] | Valores de ocurrencia y agregados observados con política global, desactivación y sustitución por proyecto. [Corrida][prueba tags SDK] | Ingesta, detalle, índice, filtro, reintento y vuelta a GlitchTip verificados. La migración nativa conserva los registros anteriores. [Corrida][prueba tags SDK] · [#69] |
| Depuración de contextos y breadcrumbs | Aplicar la política efectiva a los contextos y breadcrumbs del SDK y mantener legible su estructura. [Errores] · [configuración de instancia] | Campos anidados, pares y claves permitidas observados con políticas de instancia y proyecto. [Corrida][prueba depuración contexto] | Navegador, reinicio nativo y reemplazo bidireccional verificados. Cada política produjo los mismos valores al consultar las ocurrencias. [Corrida][prueba depuración contexto] · [#70] |
| Depuración de mensajes y excepciones del SDK | Aplicar la política al texto de mensajes, tipos y valores de excepción antes de guardar, agrupar e indexar. [Errores] · [configuración de instancia] | Ocurrencias, títulos y agrupación observados con la política efectiva. [Corrida][prueba depuración texto] | Navegador, reinicio nativo y reemplazo verificados. La referencia leyó una tercera ocurrencia bajo el mismo ID de issue y buscó el texto depurado. [Corrida][prueba depuración texto] · [#71] |
| Depuración de texto de frames del SDK | Aplicar la política a función, archivo y módulo antes de guardar y calcular la ubicación del issue. [Errores] · [configuración de instancia] | Campos y ubicación observados con política global, opt-out y override de archivo. [Corrida][prueba depuración frames] | Reinicio nativo y reemplazo verificados. Los valores filtrados conservaron el número de línea y el ID de issue. [Corrida][prueba depuración frames] · [#73] |
| Depuración de reportes CSP | Aplicar la política al texto del reporte y generar el título de los datos depurados. [Errores] · [configuración de instancia] | URLs, muestra, título y campos estructurales observados con política global y overrides. [Corrida][prueba depuración CSP] | Recepción, lectura, reinicio nativo y reemplazo verificados. GlitchTip leyó informes nuevos, incluido el resultado ante una política malformada. [Corrida][prueba depuración CSP] · [#72] |
| Ingesta legacy por store | Recibir excepciones JSON planas y gzip por `store`, devolver el ID y rechazar un reintento duplicado. [ingesta] | JSON y gzip observados con el mismo proyecto y DSN. [Corrida][prueba store] | Ambas variantes verificadas en el reemplazo y JSON plano en base propia. [Corrida][prueba store] |
| Pausa completa de ingesta | Respetar la pausa de organización o una tasa de 100 en proyecto u organización. [ingesta] · [proyectos] | Envelope, store y CSP retornaron 429 y Retry-After de 600 s. [Corrida][prueba pausa ingesta] | Respuestas, ausencia de nuevas ocurrencias, lecturas anteriores y proyecto de control verificados sobre la misma base. [Corrida][prueba pausa ingesta] · [#75] |
| Ingesta con deflate | Recibir envelope, store y CSP comprimidos con deflate envuelto en zlib o crudo. [ingesta] | Ambas formas aceptadas, flujos inválidos rechazados con 400. [Corrida][prueba deflate] | Ocurrencias consultadas en nativo y en ambos sentidos sobre la misma base, URL y DSN. [Corrida][prueba deflate] · [#76] |
| Ingesta con Brotli | Recibir envelope, store y CSP con la codificación HTTP br. [ingesta] | HTTP 200 en envelope y store, 201 en CSP y 400 con un flujo malformado. [Corrida][prueba Brotli] | Las ocurrencias esperadas conservaron su ID tras reiniciar y después de alternar los servicios sobre la misma base, URL y DSN. [Corrida][prueba Brotli] · [#77] |
| Ingesta con Zstandard | Recibir envelope, store y CSP con la codificación HTTP zstd. [ingesta] | HTTP 200 en envelope y store, 201 en CSP y 400 con un flujo malformado. [Corrida][prueba Zstandard] | Las ocurrencias esperadas conservaron su ID tras reiniciar y después de alternar sobre la misma base, URL y DSN. La candidata limita la ventana del decodificador a 8 MiB. [Corrida][prueba Zstandard] · [#78] |
| Tasas parciales de ingesta | Respetar las tasas existentes de proyecto y organización antes de procesar envelope, store y CSP. [ingesta] · [proyectos] | Se observaron aceptaciones y HTTP 429 con Retry-After de 97 s para tasa de organización de 40 y 115 s si el proyecto tenía tasa de 43. [Corrida][prueba tasas parciales] | Respuestas, ocurrencias exactas y pausa completa verificadas al alternar sobre la misma base, URL y DSN. [Corrida][prueba tasas parciales] · [#79] |
| Límite predeterminado de ingesta sin comprimir | Aplicar un máximo de 5 MiB en envelope y 15 MiB en store y CSP. [ingesta] · [configuración de instancia] | La referencia aceptó exactamente el límite y devolvió 413 un byte por encima en las tres rutas. [Corrida][prueba límite sin comprimir] | Los nueve resultados y las ocurrencias exactas se verificaron en el reemplazo. El modo nativo conservó los IDs después del reinicio. [Corrida][prueba límite sin comprimir] · [#80] |
| Límite predeterminado del cuerpo decodificado | Aplicar el límite de 5 MiB tras decodificar la solicitud. [ingesta] · [configuración de instancia] | Con gzip, las tres rutas aceptaron exactamente el límite. Un byte más devolvió 413 en envelope y 400 en store y CSP. [Corrida][prueba límite gzip] | Las nueve respuestas gzip, los IDs y la ausencia de ocurrencias en exceso se verificaron al alternar. Los tres IDs aceptados en nativo sobrevivieron al reinicio. [Corrida][prueba límite gzip] · [#81] |
| Límites de ingesta de la instalación | Mantener los valores de DATA_UPLOAD_MAX_MEMORY_SIZE y GLITCHTIP_MAX_UNZIPPED_PAYLOAD_SIZE al sustituir el servicio. [ingesta] · [configuración de instancia] | Se observaron límites sin overrides, con 6 MiB decodificados y 8 MiB de cuerpo, y con 6 MiB decodificados y 5 MiB de cuerpo. [Corrida][prueba límites configurados] | Los límites y las ocurrencias exactas se verificaron en las tres pruebas de reemplazo. La configuración 6/8 conservó los IDs nativos tras reiniciar. [Corrida][prueba límites configurados] · [#82] |
| Otros límites de ingreso comprimido | Verificar los límites exactos de cuerpo y de salida para las demás codificaciones, incluidos errores que coinciden con el límite. [ingesta] | Pendiente | Pendiente · [#33] |
| Anonimización y depuración de datos | Aplicar reglas de instancia y proyecto a las demás secciones de la telemetría y consultar el resultado depurado en interfaces autenticadas. [configuración de instancia] · [administración de proyectos] | Pendiente | Pendiente · [#34] |
| CSP y reportes de seguridad del navegador | Configurar la URL del proyecto en `report-uri` y consultar el informe CSP. [CSP] · [ingesta] | Reporte `application/csp-report` y campos observados por API. [Corrida][prueba CSP] | URL, reporte de Chromium y lectura verificados, incluido el reemplazo sobre la misma base. [Corrida][prueba CSP] |
| Agrupación de errores Go | Mantener el issue al recibir de nuevo la misma excepción con el mismo DSN, separar una excepción distinta e ignorar el reintento del mismo ID. [Errores] · [eventos] | Agrupación predeterminada y excepción distinta observadas. [Corrida][prueba agrupación] | ID y recuento verificados con cada servicio como primer escritor. [Corrida][prueba agrupación] · [#39] |
| Agrupación predeterminada en el endpoint legacy store | Repetir una excepción de Python con el mismo DSN y conservar su issue aunque se cambie de servidor. [ingesta] · [eventos] | GlitchTip agrupó dos eventos iguales en el issue original antes del cambio de servidor. [prueba eliminar equipo] | Brecha observada. GlitchTip leyó ambos eventos escritos por GoodSentry al volver, pero ninguno de los dos proyectos conservó el ID del issue original para el nuevo evento legacy. [prueba eliminar equipo] |
| Consulta por ID corto | Resolver un ID corto de issue en la organización elegida y abrir su detalle. [ID corto] | API autenticada observada con mayúsculas, minúsculas y una organización de control. [Corrida][prueba ID corto] | Lookup en portal y conservación del ID corto verificados en ambos sentidos sobre la misma base. [Corrida][prueba ID corto] · [#40] |
| Issues por entorno | Filtrar los issues de un proyecto por el entorno de sus ocurrencias y conservar el recuento total del issue. [filtros de issues] | Filtro y resumen de tags de entorno observados. [Corrida][prueba filtro entorno] | Portal nativo y compartido verificados. GlitchTip incluyó el evento escrito por GoodSentry en su filtro y resumen. [Corrida][prueba filtro entorno] · [#41] |
| Issues por estado y entorno | Filtrar por estado y combinarlo con entorno conservando el recuento total del issue. [filtros de issues] | Intersección y recuentos observados en GlitchTip. [Corrida][prueba filtro estado] | Portal nativo y compartido verificados. Una recurrencia del SDK reabrió el mismo issue y GlitchTip leyó el estado nuevo y las ocurrencias anteriores. [Corrida][prueba filtro estado] · [#63] |
| Orden de issues por proyecto | Ordenar por último o primer avistamiento, mayor o menor frecuencia, y mayor o menor prioridad. [filtros de issues] | Los seis órdenes observados antes y después de una ocurrencia. [Corrida][prueba orden de issues] | Portal nativo y compartido verificados. Una recurrencia cambió el orden por último avistamiento y preservó el primer avistamiento, el ID y el recuento. [Corrida][prueba orden de issues] · [#64] |
| Búsqueda por palabras y comodines de título | Buscar por palabras completas y comodines de título con alcance de proyecto, estado y entorno. [filtros de issues] | Palabras, comodines y aislamiento observados. [Corrida][prueba búsqueda de issues] | Portal nativo y compartido verificados. GlitchTip encontró la excepción escrita por GoodSentry con el mismo ID y el mismo DSN. [Corrida][prueba búsqueda de issues] · [#65] |
| Búsqueda por nombre de archivo del stack | Encontrar el issue por el basename de un frame guardado. [filtros de issues] | Búsqueda por dos basenames y exclusión del directorio observadas por REST. [Corrida][prueba búsqueda frames] | Portal nativo y compartido verificados. La referencia volvió a encontrar el mismo issue por el archivo nuevo y el anterior. [Corrida][prueba búsqueda frames] · [#74] |
| Búsqueda, filtros y tendencias | Buscar en los demás campos del índice de SDK, usar la sintaxis de consulta estructurada y los filtros por proyecto y tiempo, e inspeccionar volumen e historial. [Errores] · [notas] · [eventos] · [estadísticas] | Pendiente | Pendiente · [#15] |
| Estado y reapertura de issues | Cambiar entre abierto, resuelto e ignorado. Una ocurrencia nueva reabre un issue resuelto manualmente, y un reintento conserva su estado. [estado de issues] | Cambio de estado y reapertura por recurrencia observados. [Corrida][prueba estado] | Estado y ocurrencias verificados en modo nativo y durante el reemplazo bidireccional. [Corrida][prueba estado] · [#43] |
| Asignación de issues a equipos | Asignar y quitar equipos de la organización sin cambiar estados ni ocurrencias. [Errores] · [eventos] | Asignación y eliminación observadas, incluso con equipos sin vínculo directo al proyecto. [Corrida][prueba asignación] | Verificado en portal nativo y base compartida. La referencia leyó cambios y retiros. [Corrida][prueba asignación] · [#57] |
| Resolución de issues en una release | Resolver en una versión concreta y conservar o reabrir según la release del evento siguiente. [Errores] · [eventos] | Se mantuvo con la misma versión o sin versión y se reabrió con otra. [Corrida][prueba resolución release] | Portal nativo y reemplazo compartido verificados. La referencia leyó la resolución y reabrió el mismo issue. [Corrida][prueba resolución release] · [#58] |
| Comentarios de issues | Consultar y añadir comentarios con autor y fecha, conservando el estado y las ocurrencias. [Errores] · [comentarios] | Lectura y alta desde la referencia verificadas. [Corrida][prueba comentarios] | Portal nativo y reemplazo compartido verificados. GlitchTip leyó el nuevo comentario con su autor. [Corrida][prueba comentarios] · [#59] |
| Moderación de comentarios | Editar y eliminar comentarios según autoría o permiso de manager u owner. [comentarios] | Edición, eliminación y rechazo por permisos en rutas de organización observados. [Corrida][prueba moderación] | Portal nativo y reemplazo compartido verificados. La referencia conservó autores, fechas, issues y eventos. [Corrida][prueba moderación] · [#60] |
| Resolución hasta la próxima release | Resolver con la última release registrada en el proyecto, o sin una versión si el catálogo está vacío. [eventos] | Se observó el anclaje por fecha de registro y el caso sin releases. [Corrida][prueba siguiente release] | Portal nativo y reemplazo compartido verificados. GlitchTip reabrió los mismos issues al recibir otra release. [Corrida][prueba siguiente release] · [#61] |
| Asignación de issues a personas | Elegir una cuenta de la organización y sustituir una asignación a otra persona o a un equipo. [eventos] | Asignación a un miembro y rechazo de una cuenta ajena observados. [Corrida][prueba asignación personal] | Portal compartido verificado sobre la misma base. GlitchTip leyó los mismos IDs de usuario e issue. [Corrida][prueba asignación personal] · [#62] |
| Resumen de tags de issues por REST | Leer todos los tags de un issue o filtrar una clave por la ruta de su organización. [eventos] | Forma, totales, filtro y alcance observados. [Corrida][prueba REST tags de issues] | API Bearer compartida verificada. GlitchTip volvió a leer todos los valores y recuentos después de una nueva ocurrencia y su reintento. [Corrida][prueba REST tags de issues] · [#66] |
| Tags y navegación por entorno desde el detalle | Consultar valores, recuentos y porcentajes y abrir el listado filtrado por un entorno. [Errores] · [eventos] | Recuentos por tag observados por REST; panel y navegación identificados en el cliente fijado. [Corrida][prueba portal tags] | Portal nativo y compartido verificados. Los cambios por una nueva ocurrencia aparecen en el detalle y el enlace conserva el proyecto. [Corrida][prueba portal tags] · [#67] |
| Filtrar issues por valores de tags | Enlazar los valores desde el detalle y combinarlos con los filtros del listado. [filtros de issues] | Valores exactos de release y un tag propio observados por REST. [Corrida][prueba filtro tags] | Enlaces y filtros verificados en portal nativo y compartido. Se conserva el ámbito de proyecto, los totales y los demás criterios al quitar el tag. [Corrida][prueba filtro tags] · [#68] |
| Triaje de issues | Usar rutas REST de comentarios y cambios de estado, operar en lote, fusionar y explorar ocurrencias agrupadas, hashes, tags y commits cuando existan. [Errores] · [rutas web] · [eventos] | Pendiente | Pendiente · [#15] |
| Comentarios y detalle | Añadir, editar y borrar comentarios. Navegar ocurrencias, examinar tags, contexto y stack, y consultar el JSON de un evento. [rutas web] · [eventos] | Detalle de una ocurrencia observado por API. [Corrida][prueba 7] | Pendiente |
| Feedback | Enviar `user_report` o `feedback` y consultar el reporte asociado a una ocurrencia reciente. [ingesta] · [eventos] | Ambos formatos y asociación observados por API. [Corrida][prueba feedback] | Ambos formatos y el SDK moderno verificados, incluido el reemplazo sobre la misma base. [Corrida][prueba feedback] |
| Source maps y artefactos de navegador | Subir archivos de release o un artifact bundle y comprobar que un error identifica la ubicación original. [CLI] · [archivos] · [notas] | Pendiente | Pendiente |
| Minidump y símbolos nativos | Enviar un minidump por endpoint o envelope, subir archivos de depuración admitidos y examinar un stack simbolizado. [notas] · [ingesta] · [símbolos] | Pendiente | Pendiente |
| Releases registradas por el SDK | Registrar la versión del evento, consultarla en el catálogo del proyecto y abrirla desde el evento. Conservar la primera y última release del issue y respetar su condición de reapertura. [releases] · [eventos] | Registro, catálogo y condición de resolución observados. [Corrida][prueba release SDK] | Portal nativo y compartido verificados. La referencia leyó la nueva versión, sus eventos y la proyección del issue. [Corrida][prueba release SDK] · [#44] |
| Registro manual de releases | Registrar una versión y su referencia opcional en un proyecto antes del primer evento. Conservar la fecha y asociar el evento cuando llegue. [releases] | Registro y reintento sin duplicado observados. [Corrida][prueba release manual] | Portal, metadatos y asociación verificados en modo nativo y sobre la misma base. [Corrida][prueba release manual] · [#45] |
| Deploys de una release | Registrar y consultar entorno, enlace y tiempos del deploy. Comprobar su inclusión en el recuento de la release. [releases] | Registro, catálogo y contador observados. [Corrida][prueba deploy] | Portal nativo y compartido verificados, con ambos registros y recuento conservados tras volver a GlitchTip. [Corrida][prueba deploy] · [#46] |
| Commits de una release | Asociar, consultar y reemplazar una lista ordenada de commits con mensaje y autor opcional. Conservar el resto de la release. [releases] | Lista y contador observados. [Corrida][prueba commits] | Portal nativo y compartido verificados. GlitchTip leyó el reemplazo y conservó los dos deploys. [Corrida][prueba commits] · [#47] |
| Repositorios de una organización | Registrar y listar repositorios con URL y metadatos de proveedor. Mostrar la asociación de una release. [repositorios] · [releases] | Catálogo REST, duplicado HTTP 409 y asociación mediante el administrador observados. [Corrida][prueba repositorios] | Catálogo compartido en ambas direcciones y lectura de la asociación verificados. Asignación nativa verificada. [Corrida][prueba repositorios] · [#48] |
| Edición de releases | Cambiar la referencia de origen y la fecha de lanzamiento de una release vinculada a uno o más proyectos. [releases] | Actualización por las rutas REST de proyecto y organización observada. [Corrida][prueba edición de release] | Portal nativo y reemplazo compartido verificados. Se conservaron las asociaciones, el evento, el commit y el deploy. [Corrida][prueba edición de release] · [#49] |
| Detalle REST de una release | Consultar una versión por proyecto u organización con un token existente. [releases] | GET autenticado en ambos ámbitos y casos de rechazo observados. [Corrida][prueba REST release] | Rutas y token v7 verificados en almacenamiento compartido. GoodSentry omite proyectos eliminados. [Corrida][prueba REST release] · [#50] |
| Edición REST de una release | Cambiar referencia y fecha de lanzamiento por proyecto y organización con un token existente. [releases] | PUT autenticado con fechas explícitas, nulos y valor predeterminado observado. [Corrida][prueba PUT release] | Escritura compartida verificada. El PUT sin credencial válida devuelve HTTP 401 en GoodSentry y devolvió 403 en la referencia. [Corrida][prueba PUT release] · [#51] |
| Registro REST de releases | Registrar por proyecto u organización con token existente, reintentar y ampliar las asociaciones. [releases] | POST y reintentos secuenciales y concurrentes observados. [Corrida][prueba registro REST] | Reemplazo compartido verificado. Se conservaron los metadatos originales y GlitchTip leyó los proyectos y el vínculo SDK. [Corrida][prueba registro REST] · [#52] |
| Catálogos REST de releases | Listar por organización y proyecto con token existente, totales y enlaces de paginación. [releases] | Catálogos, conteos, estados vacíos y navegación en ambos sentidos observados. [Corrida][prueba catálogo REST] | Cursores con fechas distintas intercambiados en ambos sentidos. GoodSentry recorrió 205 fechas empatadas. El intercambio dentro de empates grandes queda sujeto al límite de GlitchTip. [Corrida][prueba catálogo REST] · [#53] |
| Deploys de release por REST | Registrar y listar despliegues mediante la API con token y rol aplicables. [releases] | GET y POST con o sin barra final, fechas opcionales y alta concurrente observados. [Corrida][prueba deploy REST] | Reemplazo compartido verificado. GlitchTip leyó cuatro despliegues, su contador y el commit original. [Corrida][prueba deploy REST] · [#54] |
| Commits de release por REST | Consultar, vaciar y reemplazar listas ordenadas de commits mediante la API. [releases] | Ambas formas de la ruta, reintentos, conteo completo y tope de 1000 registros observados. [Corrida][prueba commits REST] | Reemplazo compartido verificado. La referencia leyó la lista escrita por GoodSentry y conservó el despliegue y metadatos. [Corrida][prueba commits REST] · [#55] |
| Eliminación REST de releases | Eliminar por organización o proyecto y conservar issues y eventos históricos. [releases] | Ambas rutas, el borrado de deploys y la conservación de estados y etiquetas observados. [Corrida][prueba eliminar release] | Reemplazo verificado para releases con eventos, commits y deploys. Se conservó un artefacto que requería su release al rechazar el borrado. [Corrida][prueba eliminar release] · [#56] |
| Asociación de repositorios en almacenamiento compartido | Vincular un repositorio y conservar las lecturas de release después del reemplazo. [releases] · [repositorios] | El detalle REST de una release vinculada devolvió HTTP 500 en la referencia. [Corrida][prueba repositorios] | Pendiente escritura de asociación compartida que conserve las lecturas públicas. [#18] |

## Rendimiento, logs y disponibilidad

| Flujo | Comportamiento y fuente | Referencia | GoodSentry |
| --- | --- | --- | --- |
| Transacciones y spans | Enviar una transacción con spans, localizar un grupo, filtrar métricas y abrir detalle, tendencia y desglose. [Rendimiento] · [ingesta] · [rendimiento API] | Pendiente | Pendiente |
| Cuellos de botella | Consultar grupos de spans y detección N+1 con una transacción de prueba. [rendimiento API] | Pendiente | Pendiente |
| Logs por envelope | Enviar un log estructurado desde un SDK Sentry u OTel con transporte compatible y consultar mensaje, severidad y atributos. [Logs] · [ingesta] | Pendiente | Pendiente |
| Logs por OTLP/HTTP directo | Enviar un lote a `/v1/logs` atribuido a un DSN. El tag registra el receptor aunque la guía general de logs lo describe de otra forma. [rutas HTTP] · [ingesta] · [Logs] | Pendiente | Pendiente |
| Investigación de logs | Buscar, filtrar y paginar, agrupar recursos, consultar estadísticas y abrir detalle con contexto de traza donde exista. [Logs] · [logs API] | Pendiente | Pendiente |
| Monitores activos | Configurar un chequeo de disponibilidad, observar caída y recuperación y consultar historial y configuración. [Uptime] · [disponibilidad API] | Pendiente | Pendiente |
| Heartbeats | Configurar monitor de heartbeat, registrar un ping, observar atraso y recuperación. [Uptime] · [disponibilidad API] | Pendiente | Pendiente |
| Página de estado | Configurar una página con monitores seleccionados y consultar estado e historial públicos. [Uptime] · [disponibilidad API] · [rutas HTTP] | Pendiente | Pendiente |

## Entrega, integraciones y operación

| Flujo | Comportamiento y fuente | Referencia | GoodSentry |
| --- | --- | --- | --- |
| Reglas de alerta | Configurar frecuencia, umbral, proyecto y entorno, ejecutar una prueba y comprobar que el disparo coincide con la regla. [Errores] · [notas] · [alertas API] | Pendiente | Pendiente |
| Webhook genérico | Configurar un receptor y comprobar que procesa el aviso. Verificar que un fallo de entrega conserva el evento. [Errores] · [alertas API] | Pendiente | Recibo y fallo verificados en base propia. Formato de la referencia pendiente. [Corrida][prueba 7] · [#8] histórico. |
| Correo | Recibir avisos de errores o disponibilidad según reglas y preferencias. [Errores] · [Uptime] · [cuentas] | Pendiente | Pendiente |
| Slack y Rocket.Chat | Configurar los destinatarios admitidos y comprobar aviso y enlace al issue en cada receptor. [Errores] · [notas] · [alertas API] | Pendiente | Pendiente |
| GitLab Error Tracking | Configurar el origen compatible con Sentry, seleccionar el proyecto GlitchTip y consultar sus errores desde GitLab. [Integraciones] | Pendiente | Pendiente |
| Grafana | Configurar la fuente de datos Sentry y comprobar consultas de datos de un proyecto y organización. [Integraciones] · [estadísticas] | Pendiente | Pendiente |
| Asistentes de SDK y CLI | Completar el intercambio de configuración del wizard y usar un CLI identificado para proyectos, releases, deploys y subida de artefactos. [CLI] · [wizard] | Pendiente | Pendiente |
| MCP | Activar Streamable HTTP, autenticar por OAuth o token y consultar organizaciones, proyectos, issues, eventos, rendimiento, monitores y logs habilitados. [MCP] · [servidor MCP] | Pendiente | Pendiente |
| Importador opcional | Importar desde el origen compatible documentado y comprobar organización, proyectos y objetos que el importador soporta. Es una herramienta independiente del reemplazo sobre la misma base. [importador] | Pendiente | Pendiente |
| Página de error integrada | Mostrar el formulario embebido de un evento y enviar un reporte que aparezca en el issue del proyecto. [API embed] | Formulario y envío ejecutados en Chromium. [Corrida][prueba feedback] | Formulario, confirmación y reporte asociado verificados en Chromium y al alternar sobre la misma base. [Corrida][prueba feedback] |
| Retención y consulta histórica | Configurar retención y archivo en almacenamiento compatible. Registrar datos de prueba y consultar datos retenidos o archivados. [Instalación] · [Archivo] | Pendiente | Pendiente |
| Administración de instancia | Arrancar y migrar con PostgreSQL, comprobar salud y versión, usar la administración Django cuando está habilitada y consultar métricas de instancia si se habilitaron. [Instalación] · [rutas HTTP] | Arranque, migraciones, salud y versión observados. [Corrida][prueba 7] | Pendiente |

## Límites del inventario

- El [spec #9] excluye facturación, funciones exclusivas de SaaS, reproducción visual o de la implementación interna, escritura simultánea y exportación/importación como mecanismo de reemplazo.
- El [esquema de ingesta] clasifica como ignorados los items de sesión, client report, check-in, perfil, replay, span independiente, trace metric y adjuntos genéricos. El minidump y los spans dentro de una transacción tienen rutas de procesamiento propias. La ruta de reprocessing de proyectos declara un resultado de compatibilidad sin reprocesamiento. [proyectos]
- La [API] y la aplicación web incluyen rutas condicionadas por flags o permisos. La evidencia de una ruta expuesta acredita la superficie, y cada fila registra por separado el resultado funcional observado.

[spec #9]: https://github.com/jerolan/good-sentry/issues/9
[#11]: https://github.com/jerolan/good-sentry/issues/11
[#6]: ../verify/candidate/evidence.md
[#8]: ../verify/webhook/evidence.md
[mapa #3]: https://github.com/jerolan/good-sentry/blob/4943d120d708c92706e0e60b17013c9acfe9be84/docs/feature-map.md
[prueba 7]: ../verify/reference/v7-evidence.md
[reemplazo SDK]: ../verify/replacement/evidence.md
[prueba store]: ../verify/replacement/legacy-store-evidence.md
[prueba CSP]: ../verify/replacement/csp-evidence.md
[prueba navegador]: ../verify/replacement/browser-sdk-evidence.md
[prueba asignación personal]: ../verify/replacement/issue-person-assignment-evidence.md
[#62]: https://github.com/jerolan/good-sentry/issues/62
[#63]: https://github.com/jerolan/good-sentry/issues/63
[#64]: https://github.com/jerolan/good-sentry/issues/64
[#65]: https://github.com/jerolan/good-sentry/issues/65
[#66]: https://github.com/jerolan/good-sentry/issues/66
[#67]: https://github.com/jerolan/good-sentry/issues/67
[#68]: https://github.com/jerolan/good-sentry/issues/68
[#69]: https://github.com/jerolan/good-sentry/issues/69
[#70]: https://github.com/jerolan/good-sentry/issues/70
[#71]: https://github.com/jerolan/good-sentry/issues/71
[#72]: https://github.com/jerolan/good-sentry/issues/72
[#73]: https://github.com/jerolan/good-sentry/issues/73
[#74]: https://github.com/jerolan/good-sentry/issues/74
[#75]: https://github.com/jerolan/good-sentry/issues/75
[#76]: https://github.com/jerolan/good-sentry/issues/76
[prueba siguiente release]: ../verify/replacement/issue-next-release-resolution-evidence.md
[#61]: https://github.com/jerolan/good-sentry/issues/61
[prueba moderación]: ../verify/replacement/issue-comment-moderation-evidence.md
[#60]: https://github.com/jerolan/good-sentry/issues/60
[prueba comentarios]: ../verify/replacement/issue-comments-evidence.md
[#59]: https://github.com/jerolan/good-sentry/issues/59
[comentarios]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/comments.py
[prueba resolución release]: ../verify/replacement/issue-release-resolution-evidence.md
[#58]: https://github.com/jerolan/good-sentry/issues/58
[prueba asignación]: ../verify/replacement/issue-team-assignment-evidence.md
[#57]: https://github.com/jerolan/good-sentry/issues/57
[prueba eliminar release]: ../verify/replacement/release-delete-api-evidence.md
[#56]: https://github.com/jerolan/good-sentry/issues/56
[prueba commits REST]: ../verify/replacement/release-commits-api-evidence.md
[#55]: https://github.com/jerolan/good-sentry/issues/55
[prueba deploy REST]: ../verify/replacement/release-deployment-api-evidence.md
[#54]: https://github.com/jerolan/good-sentry/issues/54
[prueba catálogo REST]: ../verify/replacement/release-catalog-api-evidence.md
[#53]: https://github.com/jerolan/good-sentry/issues/53
[prueba registro REST]: ../verify/replacement/release-registration-api-evidence.md
[#52]: https://github.com/jerolan/good-sentry/issues/52
[prueba PUT release]: ../verify/replacement/release-update-api-evidence.md
[#51]: https://github.com/jerolan/good-sentry/issues/51
[prueba REST release]: ../verify/replacement/release-detail-api-evidence.md
[#50]: https://github.com/jerolan/good-sentry/issues/50
[prueba edición de release]: ../verify/replacement/release-metadata-evidence.md
[#49]: https://github.com/jerolan/good-sentry/issues/49
[prueba repositorios]: ../verify/replacement/release-repository-evidence.md
[#48]: https://github.com/jerolan/good-sentry/issues/48
[prueba commits]: ../verify/replacement/release-commits-evidence.md
[#47]: https://github.com/jerolan/good-sentry/issues/47
[prueba deploy]: ../verify/replacement/release-deploy-evidence.md
[#46]: https://github.com/jerolan/good-sentry/issues/46
[prueba release manual]: ../verify/replacement/manual-release-evidence.md
[#45]: https://github.com/jerolan/good-sentry/issues/45
[prueba release SDK]: ../verify/replacement/sdk-release-evidence.md
[#44]: https://github.com/jerolan/good-sentry/issues/44
[#18]: https://github.com/jerolan/good-sentry/issues/18
[prueba estado]: ../verify/replacement/issue-status-evidence.md
[estado de issues]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py
[#43]: https://github.com/jerolan/good-sentry/issues/43
[prueba regeneración respaldo perfil]: ../verify/replacement/account-recovery-portal-evidence.md
[prueba regeneración respaldo REST]: ../verify/replacement/account-recovery-rotate-evidence.md
[prueba códigos disponibles]: ../verify/replacement/account-recovery-list-evidence.md
[prueba alta TOTP REST]: ../verify/replacement/account-totp-activation-evidence.md
[prueba retomar TOTP]: ../verify/replacement/account-recovery-resume-evidence.md
[prueba vista previa respaldo]: ../verify/replacement/account-recovery-preview-evidence.md
[prueba asistente TOTP]: ../verify/replacement/account-recovery-wizard-evidence.md
[prueba retiro TOTP REST]: ../verify/replacement/account-totp-removal-evidence.md
[prueba retiro TOTP perfil]: ../verify/replacement/account-totp-removal-portal-evidence.md
[prueba alta passkey sin TOTP]: ../verify/replacement/account-webauthn-passkey-no-totp-evidence.md
[prueba inicio passkey]: ../verify/replacement/account-webauthn-passkey-login-evidence.md
[prueba alta passkey TOTP]: ../verify/replacement/account-webauthn-passkey-register-evidence.md
[prueba renombrar llave]: ../verify/replacement/account-webauthn-rename-evidence.md
[prueba alta TOTP con llave]: ../verify/replacement/account-totp-key-owner-enroll-evidence.md
[prueba alta otra llave]: ../verify/replacement/account-webauthn-additional-register-evidence.md
[prueba alta primera llave]: ../verify/replacement/account-webauthn-first-register-evidence.md
[prueba retiro última llave perfil]: ../verify/replacement/account-webauthn-last-remove-portal-evidence.md
[prueba retiro WebAuthn restante perfil]: ../verify/replacement/account-webauthn-key-only-remove-portal-evidence.md
[prueba retiro última llave]: ../verify/replacement/account-webauthn-last-remove-evidence.md
[prueba retiro WebAuthn restante]: ../verify/replacement/account-webauthn-key-only-remove-evidence.md
[prueba retiro WebAuthn perfil]: ../verify/replacement/account-webauthn-remove-portal-evidence.md
[prueba retiro WebAuthn REST]: ../verify/replacement/account-webauthn-remove-evidence.md
[prueba alta WebAuthn perfil]: ../verify/replacement/account-webauthn-register-portal-evidence.md
[prueba alta WebAuthn REST]: ../verify/replacement/account-webauthn-register-evidence.md
[prueba inicio WebAuthn]: ../verify/replacement/account-webauthn-signin-evidence.md
[prueba respaldo WebAuthn]: ../verify/replacement/account-webauthn-recovery-evidence.md
[prueba MFA mixta]: ../verify/replacement/account-webauthn-mixed-evidence.md
[prueba retiro TOTP con llave]: ../verify/replacement/account-webauthn-app-removal-evidence.md
[prueba retiro TOTP perfil con llave]: ../verify/replacement/account-webauthn-app-removal-portal-evidence.md
[prueba perfil MFA]: ../verify/replacement/account-authenticator-portal-evidence.md
[prueba catálogo autenticadores]: ../verify/replacement/account-authenticator-catalog-evidence.md
[prueba inicio respaldo]: ../verify/replacement/account-recovery-signin-evidence.md
[prueba inicio TOTP]: ../verify/replacement/account-totp-signin-evidence.md
[prueba sesión]: ../verify/replacement/session-evidence.md
[prueba sesión correo alterno]: ../verify/replacement/account-email-alias-login-evidence.md
[#42]: https://github.com/jerolan/good-sentry/issues/42
[prueba filtro entorno]: ../verify/replacement/environment-filter-evidence.md
[prueba filtro estado]: ../verify/replacement/issue-status-filter-evidence.md
[prueba orden de issues]: ../verify/replacement/issue-order-evidence.md
[prueba búsqueda de issues]: ../verify/replacement/issue-text-search-evidence.md
[prueba REST tags de issues]: ../verify/replacement/issue-tags-api-evidence.md
[prueba portal tags]: ../verify/replacement/issue-portal-tags-evidence.md
[prueba filtro tags]: ../verify/replacement/issue-tag-filter-evidence.md
[prueba tags SDK]: ../verify/replacement/sdk-custom-tags-evidence.md
[prueba depuración contexto]: ../verify/replacement/sdk-context-scrub-evidence.md
[prueba depuración texto]: ../verify/replacement/sdk-message-scrub-evidence.md
[prueba depuración CSP]: ../verify/replacement/csp-policy-scrub-evidence.md
[prueba depuración frames]: ../verify/replacement/sdk-frame-scrub-evidence.md
[prueba búsqueda frames]: ../verify/replacement/issue-frame-search-evidence.md
[prueba pausa ingesta]: ../verify/replacement/ingest-hard-pause-evidence.md
[prueba tasas parciales]: ../verify/replacement/ingest-partial-throttle-evidence.md
[#79]: https://github.com/jerolan/good-sentry/issues/79
[prueba deflate]: ../verify/replacement/ingest-deflate-evidence.md
[prueba Brotli]: ../verify/replacement/ingest-brotli-evidence.md
[prueba Zstandard]: ../verify/replacement/ingest-zstd-evidence.md
[prueba límite sin comprimir]: ../verify/replacement/ingest-identity-limit-evidence.md
[prueba límite gzip]: ../verify/replacement/ingest-encoded-limit-evidence.md
[prueba límites configurados]: ../verify/replacement/ingest-configured-limits-evidence.md
[#82]: https://github.com/jerolan/good-sentry/issues/82
[#81]: https://github.com/jerolan/good-sentry/issues/81
[#80]: https://github.com/jerolan/good-sentry/issues/80
[#78]: https://github.com/jerolan/good-sentry/issues/78
[#77]: https://github.com/jerolan/good-sentry/issues/77
[#33]: https://github.com/jerolan/good-sentry/issues/33
[filtros de issues]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/services.py
[#41]: https://github.com/jerolan/good-sentry/issues/41
[prueba ID corto]: ../verify/replacement/short-id-evidence.md
[ID corto]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/issue_events/api/issues.py
[#40]: https://github.com/jerolan/good-sentry/issues/40
[prueba agrupación]: ../verify/replacement/grouping-evidence.md
[#39]: https://github.com/jerolan/good-sentry/issues/39
[prueba entornos]: ../verify/replacement/environments-evidence.md
[#15]: https://github.com/jerolan/good-sentry/issues/15
[#35]: https://github.com/jerolan/good-sentry/issues/35
[#38]: https://github.com/jerolan/good-sentry/issues/38
[prueba claves]: ../verify/replacement/key-rotation-evidence.md
[prueba detalle clave]: ../verify/replacement/project-key-detail-evidence.md
[prueba alta clave REST]: ../verify/replacement/project-key-create-evidence.md
[prueba catálogo de claves]: ../verify/replacement/project-key-catalog-evidence.md
[prueba revocación REST]: ../verify/replacement/project-key-revoke-evidence.md
[prueba detalle proyecto]: ../verify/replacement/project-detail-read-evidence.md
[prueba edición proyecto]: ../verify/replacement/project-detail-update-evidence.md
[prueba vínculo de equipo]: ../verify/replacement/project-team-attach-evidence.md
[prueba desvincular equipo]: ../verify/replacement/project-team-detach-evidence.md
[prueba catálogo equipos proyecto]: ../verify/replacement/project-team-catalog-evidence.md
[prueba catálogo proyectos equipo]: ../verify/replacement/team-project-catalog-evidence.md
[prueba catálogo proyectos organización]: ../verify/replacement/org-project-catalog-evidence.md
[prueba catálogo proyectos cuenta]: ../verify/replacement/account-project-catalog-evidence.md
[prueba alta REST de proyecto]: ../verify/replacement/team-project-create-evidence.md
[prueba baja proyecto]: ../verify/replacement/project-delete-evidence.md
[prueba metadatos portal]: ../verify/replacement/project-portal-settings-evidence.md
[prueba vínculo equipo portal]: ../verify/replacement/project-portal-team-link-evidence.md
[prueba desvincular equipo portal]: ../verify/replacement/project-portal-team-unlink-evidence.md
[prueba baja portal]: ../verify/replacement/project-portal-delete-evidence.md
[prueba catálogo tokens de cuenta]: ../verify/replacement/account-token-catalog-evidence.md
[prueba alta tokens de cuenta]: ../verify/replacement/account-token-create-evidence.md
[prueba revocación tokens de cuenta]: ../verify/replacement/account-token-revoke-evidence.md
[prueba portal tokens de cuenta]: ../verify/replacement/account-token-portal-evidence.md
[prueba alta tokens portal]: ../verify/replacement/account-token-portal-create-evidence.md
[prueba revocación tokens portal]: ../verify/replacement/account-token-portal-revoke-evidence.md
[prueba perfil REST]: ../verify/replacement/account-profile-read-evidence.md
[prueba edición perfil REST]: ../verify/replacement/account-profile-update-evidence.md
[prueba nombre perfil portal]: ../verify/replacement/account-profile-portal-name-evidence.md
[prueba zona horaria portal]: ../verify/replacement/account-profile-portal-time-zone-evidence.md
[prueba tema portal]: ../verify/replacement/account-profile-portal-theme-evidence.md
[prueba lista correos REST]: ../verify/replacement/account-email-list-evidence.md
[prueba correos portal]: ../verify/replacement/account-email-portal-list-evidence.md
[prueba retiro correo REST]: ../verify/replacement/account-email-removal-evidence.md
[prueba retiro correo portal]: ../verify/replacement/account-email-portal-removal-evidence.md
[prueba confirmación correo REST]: ../verify/replacement/account-email-verification-evidence.md
[prueba confirmación correo portal]: ../verify/replacement/account-email-confirmation-portal-evidence.md
[prueba confirmación correo principal]: ../verify/replacement/account-email-primary-confirmation-evidence.md
[prueba alta correo REST]: ../verify/replacement/account-email-addition-evidence.md
[prueba reenvío correo REST]: ../verify/replacement/account-email-resend-evidence.md
[prueba alta correo portal]: ../verify/replacement/account-email-portal-addition-evidence.md
[prueba reenvío correo portal]: ../verify/replacement/account-email-portal-resend-evidence.md
[prueba reenvío correo principal]: ../verify/replacement/account-email-primary-resend-evidence.md
[prueba correo principal REST]: ../verify/replacement/account-email-primary-evidence.md
[prueba correo principal portal]: ../verify/replacement/account-email-portal-primary-evidence.md
[prueba cambio contraseña REST]: ../verify/replacement/account-password-change-evidence.md
[prueba cambio contraseña portal]: ../verify/replacement/account-password-portal-evidence.md
[prueba notificación predeterminada REST]: ../verify/replacement/account-notification-default-evidence.md
[prueba notificación predeterminada portal]: ../verify/replacement/account-notification-portal-evidence.md
[prueba excepciones de avisos REST]: ../verify/replacement/account-alert-preferences-evidence.md
[prueba edición excepciones de avisos REST]: ../verify/replacement/account-alert-preference-write-evidence.md
[prueba excepciones de avisos portal]: ../verify/replacement/account-alert-preference-portal-evidence.md
[#100]: https://github.com/jerolan/good-sentry/issues/100
[#101]: https://github.com/jerolan/good-sentry/issues/101
[#102]: https://github.com/jerolan/good-sentry/issues/102
[#103]: https://github.com/jerolan/good-sentry/issues/103
[#104]: https://github.com/jerolan/good-sentry/issues/104
[#105]: https://github.com/jerolan/good-sentry/issues/105
[#106]: https://github.com/jerolan/good-sentry/issues/106
[#107]: https://github.com/jerolan/good-sentry/issues/107
[#108]: https://github.com/jerolan/good-sentry/issues/108
[#109]: https://github.com/jerolan/good-sentry/issues/109
[#110]: https://github.com/jerolan/good-sentry/issues/110
[#111]: https://github.com/jerolan/good-sentry/issues/111
[#112]: https://github.com/jerolan/good-sentry/issues/112
[#113]: https://github.com/jerolan/good-sentry/issues/113
[#114]: https://github.com/jerolan/good-sentry/issues/114
[#115]: https://github.com/jerolan/good-sentry/issues/115
[#116]: https://github.com/jerolan/good-sentry/issues/116
[#117]: https://github.com/jerolan/good-sentry/issues/117
[#118]: https://github.com/jerolan/good-sentry/issues/118
[#119]: https://github.com/jerolan/good-sentry/issues/119
[#120]: https://github.com/jerolan/good-sentry/issues/120
[#121]: https://github.com/jerolan/good-sentry/issues/121
[#122]: https://github.com/jerolan/good-sentry/issues/122
[#123]: https://github.com/jerolan/good-sentry/issues/123
[#124]: https://github.com/jerolan/good-sentry/issues/124
[#125]: https://github.com/jerolan/good-sentry/issues/125
[#126]: https://github.com/jerolan/good-sentry/issues/126
[#127]: https://github.com/jerolan/good-sentry/issues/127
[#128]: https://github.com/jerolan/good-sentry/issues/128
[#129]: https://github.com/jerolan/good-sentry/issues/129
[#130]: https://github.com/jerolan/good-sentry/issues/130
[#131]: https://github.com/jerolan/good-sentry/issues/131
[#132]: https://github.com/jerolan/good-sentry/issues/132
[#133]: https://github.com/jerolan/good-sentry/issues/133
[#134]: https://github.com/jerolan/good-sentry/issues/134
[#135]: https://github.com/jerolan/good-sentry/issues/135
[#136]: https://github.com/jerolan/good-sentry/issues/136
[#137]: https://github.com/jerolan/good-sentry/issues/137
[#138]: https://github.com/jerolan/good-sentry/issues/138
[#139]: https://github.com/jerolan/good-sentry/issues/139
[#140]: https://github.com/jerolan/good-sentry/issues/140
[#141]: https://github.com/jerolan/good-sentry/issues/141
[#142]: https://github.com/jerolan/good-sentry/issues/142
[#143]: https://github.com/jerolan/good-sentry/issues/143
[#144]: https://github.com/jerolan/good-sentry/issues/144
[#145]: https://github.com/jerolan/good-sentry/issues/145
[#146]: https://github.com/jerolan/good-sentry/issues/146
[#147]: https://github.com/jerolan/good-sentry/issues/147
[#148]: https://github.com/jerolan/good-sentry/issues/148
[#149]: https://github.com/jerolan/good-sentry/issues/149
[#150]: https://github.com/jerolan/good-sentry/issues/150
[#151]: https://github.com/jerolan/good-sentry/issues/151
[#152]: https://github.com/jerolan/good-sentry/issues/152
[#153]: https://github.com/jerolan/good-sentry/issues/153
[#154]: https://github.com/jerolan/good-sentry/issues/154
[#155]: https://github.com/jerolan/good-sentry/issues/155
[#156]: https://github.com/jerolan/good-sentry/issues/156
[#157]: https://github.com/jerolan/good-sentry/issues/157
[#158]: https://github.com/jerolan/good-sentry/issues/158
[#159]: https://github.com/jerolan/good-sentry/issues/159
[#160]: https://github.com/jerolan/good-sentry/issues/160
[#161]: https://github.com/jerolan/good-sentry/issues/161
[#162]: https://github.com/jerolan/good-sentry/issues/162
[#163]: https://github.com/jerolan/good-sentry/issues/163
[#164]: https://github.com/jerolan/good-sentry/issues/164
[#99]: https://github.com/jerolan/good-sentry/issues/99
[#98]: https://github.com/jerolan/good-sentry/issues/98
[#97]: https://github.com/jerolan/good-sentry/issues/97
[#96]: https://github.com/jerolan/good-sentry/issues/96
[#95]: https://github.com/jerolan/good-sentry/issues/95
[#94]: https://github.com/jerolan/good-sentry/issues/94
[#93]: https://github.com/jerolan/good-sentry/issues/93
[#92]: https://github.com/jerolan/good-sentry/issues/92
[#91]: https://github.com/jerolan/good-sentry/issues/91
[#90]: https://github.com/jerolan/good-sentry/issues/90
[#89]: https://github.com/jerolan/good-sentry/issues/89
[#88]: https://github.com/jerolan/good-sentry/issues/88
[#87]: https://github.com/jerolan/good-sentry/issues/87
[#86]: https://github.com/jerolan/good-sentry/issues/86
[#85]: https://github.com/jerolan/good-sentry/issues/85
[#84]: https://github.com/jerolan/good-sentry/issues/84
[#83]: https://github.com/jerolan/good-sentry/issues/83
[prueba alta]: ../verify/replacement/onboarding-evidence.md
[#36]: https://github.com/jerolan/good-sentry/issues/36
[#37]: https://github.com/jerolan/good-sentry/issues/37
[prueba feedback]: ../verify/replacement/feedback-evidence.md
[#34]: https://github.com/jerolan/good-sentry/issues/34
[configuración de instancia]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/settings.py
[administración de proyectos]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/projects/admin.py
[Compose local]: ../verify/reference/compose.yaml
[release]: https://gitlab.com/glitchtip/glitchtip-backend/-/releases/v7.0.0
[endpoint de releases]: https://gitlab.com/api/v4/projects/glitchtip%2Fglitchtip-backend/releases/permalink/latest
[frontend]: https://gitlab.com/glitchtip/glitchtip-frontend/-/tree/v7.0.0
[pipeline oficial]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/.gitlab-ci.yml
[Registro OCI]: https://hub.docker.com/r/glitchtip/glitchtip/tags?name=7.0.0
[notas]: https://glitchtip.com/blog/2026-11-09-glitchtip-7-0-release/
[rutas web]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/v7.0.0/src/app/app.routes.ts
[rutas HTTP]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/urls.py
[API]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/glitchtip/api/api.py
[pantalla MFA]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/multi-factor-auth.component.html
[configuración de respaldo]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/users/api.py#L258
[asistente TOTP]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/totp/totp.component.html
[alta WebAuthn]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/profile/multi-factor-auth/webauthn/webauthn.component.html
[inicio WebAuthn]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth/authentication.service.ts
[API de autenticadores]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts
[formulario TOTP]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/login/login-totp/login-totp.component.html
[cuentas]: https://gitlab.com/glitchtip/glitchtip-backend/-/tree/v7.0.0/apps/users
[tokens]: https://gitlab.com/glitchtip/glitchtip-backend/-/tree/v7.0.0/apps/api_tokens
[organizaciones]: https://gitlab.com/glitchtip/glitchtip-backend/-/tree/v7.0.0/apps/organizations_ext
[equipos]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/teams/api.py
[proyectos]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/projects/api.py
[entornos]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/environments/api.py
[ingesta]: https://gitlab.com/glitchtip/glitchtip-backend/-/tree/v7.0.0/apps/event_ingest
[esquema de ingesta]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/schema.py
[eventos]: https://gitlab.com/glitchtip/glitchtip-backend/-/tree/v7.0.0/apps/issue_events/api
[estadísticas]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/stats/api.py
[archivos]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/files/api.py
[símbolos]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/difs/api.py
[releases]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/releases/api.py
[repositorios]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/sourcecode/api.py
[rendimiento API]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/performance/api.py
[logs API]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/logs/api.py
[disponibilidad API]: https://gitlab.com/glitchtip/glitchtip-backend/-/tree/v7.0.0/apps/uptime
[alertas API]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/alerts/api.py
[wizard]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/wizard/api.py
[servidor MCP]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/mcp/server.py
[importador]: https://gitlab.com/glitchtip/glitchtip-backend/-/tree/v7.0.0/apps/importer
[API embed]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/v7.0.0/apps/event_ingest/embed_api.py
[Inicio]: https://glitchtip.com/documentation/getting-started/
[Instalación]: https://glitchtip.com/documentation/install/
[Errores]: https://glitchtip.com/documentation/error-tracking/
[CSP]: https://glitchtip.com/blog/2022-05-26-csp/
[CLI]: https://glitchtip.com/documentation/cli/
[Rendimiento]: https://glitchtip.com/documentation/performance/
[Logs]: https://glitchtip.com/documentation/logs/
[Uptime]: https://glitchtip.com/documentation/uptime-monitoring/
[Integraciones]: https://glitchtip.com/documentation/integrations/
[MCP]: https://glitchtip.com/documentation/mcp/
[Archivo]: https://glitchtip.com/blog/2026-04-20-columnar-analytics-without-columnar-database/
[#165]: https://github.com/jerolan/good-sentry/issues/165
[API de alta]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts#L101
[prueba alta contraseña]: ../verify/replacement/account-password-signup-evidence.md
[#166]: https://github.com/jerolan/good-sentry/issues/166
[prueba confirmación alta]: ../verify/replacement/account-password-signup-mail-evidence.md
[#167]: https://github.com/jerolan/good-sentry/issues/167
[prueba catálogo organizaciones]: ../verify/replacement/organization-catalog-evidence.md
[#168]: https://github.com/jerolan/good-sentry/issues/168
[API detalle organización]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L84
[prueba detalle organización]: ../verify/replacement/organization-detail-api-evidence.md
[#189]: https://github.com/jerolan/good-sentry/issues/189
[API editar nombre organización]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L122
[prueba editar nombre REST]: ../verify/replacement/organization-name-api-evidence.md
[#190]: https://github.com/jerolan/good-sentry/issues/190
[formulario nombre organización]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/organization/organization.component.html
[prueba editar nombre navegador]: ../verify/replacement/organization-name-browser-evidence.md
[#191]: https://github.com/jerolan/good-sentry/issues/191
[API catálogo equipos organización]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/teams/api.py#L128
[prueba catálogo equipos organización]: ../verify/replacement/organization-team-catalog-api-evidence.md
[#192]: https://github.com/jerolan/good-sentry/issues/192
[API crear equipo organización]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/teams/api.py#L145
[prueba crear equipo REST]: ../verify/replacement/organization-team-create-api-evidence.md
[#193]: https://github.com/jerolan/good-sentry/issues/193
[formulario catálogo equipos]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/teams.component.html
[prueba catálogo equipos navegador]: ../verify/replacement/organization-team-browser-evidence.md
[#194]: https://github.com/jerolan/good-sentry/issues/194
[formulario crear equipo]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/new-team/new-team.html
[prueba crear equipo navegador]: ../verify/replacement/organization-team-create-browser-evidence.md
[#195]: https://github.com/jerolan/good-sentry/issues/195
[prueba crear organización]: ../verify/replacement/organization-create-evidence.md
[#169]: https://github.com/jerolan/good-sentry/issues/169
[prueba crear organización portal]: ../verify/replacement/organization-create-portal-evidence.md
[#170]: https://github.com/jerolan/good-sentry/issues/170
[prueba alta contraseña portal]: ../verify/replacement/account-password-signup-portal-evidence.md
[#171]: https://github.com/jerolan/good-sentry/issues/171
[API de recuperación]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/api/allauth-schema.d.ts#L463
[prueba recuperar contraseña]: ../verify/replacement/account-password-recovery-evidence.md
[#172]: https://github.com/jerolan/good-sentry/issues/172
[prueba recuperar contraseña portal]: ../verify/replacement/account-password-recovery-portal-evidence.md
[#173]: https://github.com/jerolan/good-sentry/issues/173
[prueba solicitar recuperación]: ../verify/replacement/account-password-recovery-request-evidence.md
[#174]: https://github.com/jerolan/good-sentry/issues/174
[Formularios de recuperación]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/reset-password/reset-password.component.html
[prueba solicitar recuperación portal]: ../verify/replacement/account-password-recovery-request-portal-evidence.md
[#175]: https://github.com/jerolan/good-sentry/issues/175
[prueba recuperación dirección verificada]: ../verify/replacement/account-password-recovery-verified-address-evidence.md
[#176]: https://github.com/jerolan/good-sentry/issues/176
[API de miembros]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L161
[prueba catálogo miembros organización]: ../verify/replacement/organization-member-catalog-evidence.md
[#177]: https://github.com/jerolan/good-sentry/issues/177
[API de detalle de miembro]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L193
[prueba detalle miembro organización]: ../verify/replacement/organization-member-detail-evidence.md
[#178]: https://github.com/jerolan/good-sentry/issues/178
[API de miembros por equipo]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L175
[prueba catálogo miembros equipo]: ../verify/replacement/team-organization-member-catalog-evidence.md
[#179]: https://github.com/jerolan/good-sentry/issues/179
[API de aceptación de invitación]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L443
[prueba aceptar invitación existente]: ../verify/replacement/organization-existing-invite-evidence.md
[#180]: https://github.com/jerolan/good-sentry/issues/180
[formulario de invitación]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/accept/accept-invite/accept-invite.component.html
[prueba invitación existente navegador]: ../verify/replacement/organization-invite-browser-evidence.md
[#181]: https://github.com/jerolan/good-sentry/issues/181
[API emitir invitación]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L219
[prueba emitir enlace de invitación]: ../verify/replacement/organization-invite-copy-link-evidence.md
[#182]: https://github.com/jerolan/good-sentry/issues/182
[correo de invitación]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/email.py#L71
[prueba SMTP de invitación]: ../verify/replacement/organization-invite-mail-evidence.md
[#183]: https://github.com/jerolan/good-sentry/issues/183
[formulario emitir invitación]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/members/new-member/new-member.component.html
[prueba emitir invitación navegador]: ../verify/replacement/organization-invite-form-evidence.md
[#186]: https://github.com/jerolan/good-sentry/issues/186
[API cambiar rol]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/organizations_ext/api.py#L349
[prueba cambiar rol REST]: ../verify/replacement/organization-member-role-api-evidence.md
[#187]: https://github.com/jerolan/good-sentry/issues/187
[prueba cambiar rol navegador]: ../verify/replacement/organization-member-role-browser-evidence.md
[#188]: https://github.com/jerolan/good-sentry/issues/188
[formulario catálogo miembros]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/members/members.component.html
[prueba catálogo miembros navegador]: ../verify/replacement/organization-members-browser-evidence.md
[#184]: https://github.com/jerolan/good-sentry/issues/184
[detalle de miembro en navegador]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/members/member-detail/member-detail.component.html
[prueba detalle miembro navegador]: ../verify/replacement/organization-member-detail-browser-evidence.md
[#185]: https://github.com/jerolan/good-sentry/issues/185

[API detalle equipo]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/teams/api.py#L74
[prueba detalle equipo REST]: ../verify/replacement/organization-team-detail-evidence.md
[#196]: https://github.com/jerolan/good-sentry/issues/196

[vista de miembros de equipo]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-members/team-members.component.html
[prueba miembros equipo navegador]: ../verify/replacement/organization-team-members-browser-evidence.md
[#197]: https://github.com/jerolan/good-sentry/issues/197

[vista de proyectos de equipo]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-projects/team-projects.component.html
[formulario añadir proyecto equipo]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-projects/team-projects.component.html#L2
[prueba proyectos equipo navegador]: ../verify/replacement/organization-team-projects-browser-evidence.md
[prueba añadir proyecto equipo]: ../verify/replacement/organization-team-project-add-browser-evidence.md
[#198]: https://github.com/jerolan/good-sentry/issues/198

[API renombrar equipo]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/teams/api.py#L91
[API eliminar equipo]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/teams/api.py#L112
[confirmación borrar equipo]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-settings/team-settings.component.ts#L85
[prueba renombrar equipo REST]: ../verify/replacement/organization-team-rename-evidence.md
[#199]: https://github.com/jerolan/good-sentry/issues/199

[formulario slug de equipo]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-settings/team-settings.component.html
[prueba renombrar equipo navegador]: ../verify/replacement/organization-team-rename-browser-evidence.md
[#200]: https://github.com/jerolan/good-sentry/issues/200

[API añadir miembro equipo]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/teams/api.py#L220
[prueba añadir miembro equipo REST]: ../verify/replacement/organization-team-join-evidence.md
[#201]: https://github.com/jerolan/good-sentry/issues/201

[API retirar miembro equipo]: https://gitlab.com/glitchtip/glitchtip-backend/-/blob/ff0d7bb2f6fb312305ee23792b14d0f3d751956b/apps/teams/api.py#L242
[prueba retirar miembro equipo REST]: ../verify/replacement/organization-team-leave-evidence.md
[#202]: https://github.com/jerolan/good-sentry/issues/202

[catálogo equipos unirse]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/teams.component.html
[prueba unirse equipo navegador]: ../verify/replacement/organization-team-join-browser-evidence.md
[#203]: https://github.com/jerolan/good-sentry/issues/203

[confirmación de salida de equipo]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/teams.component.ts#L139
[prueba salir equipo navegador]: ../verify/replacement/organization-team-leave-browser-evidence.md
[#204]: https://github.com/jerolan/good-sentry/issues/204

[formulario añadir miembro equipo]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-members/team-members.component.html
[prueba añadir miembro equipo navegador]: ../verify/replacement/organization-team-add-member-browser-evidence.md
[#205]: https://github.com/jerolan/good-sentry/issues/205

[confirmación retirar miembro equipo]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-members/team-members.component.ts#L134
[prueba retirar miembro equipo navegador]: ../verify/replacement/organization-team-remove-member-browser-evidence.md
[#206]: https://github.com/jerolan/good-sentry/issues/206

[confirmación de salida en lista]: https://gitlab.com/glitchtip/glitchtip-frontend/-/blob/f2d8ae690eeda6ccc7aed84e68b38938e47d57c1/src/app/settings/teams/team-members/team-members.component.ts#L134
[prueba salir desde lista]: ../verify/replacement/organization-team-roster-leave-browser-evidence.md
[prueba eliminar equipo]: ../verify/replacement/organization-team-delete-api-evidence.md
[prueba borrar equipo navegador]: ../verify/replacement/organization-team-delete-browser-evidence.md
[#207]: https://github.com/jerolan/good-sentry/issues/207
