# Fase 1 del piloto de GoodSentry

[Issue #7] · 22 de noviembre de 2026, hora de Ciudad de México · `codex-linux`, Linux amd64

## Entornos y revisiones

El inventario de solo lectura de Railway devolvió únicamente `production` en ambos proyectos. El servicio `dietapp` apunta a `jerolan/Dietapp:integration/dietapp-v1`. El servicio `la-guia-redactado` apunta a `jerolan/la-guia-redactado:main`. No había un portal GoodSentry ni un entorno Railway no productivo en los proyectos accesibles. La verificación se ejecutó en copias de código locales en Linux, con servidores ligados a loopback y PostgreSQL desechable. Los SHA base son las puntas de las ramas fuente consultadas, no una identificación del artefacto que atendía producción.

| Backend | Base en GitHub | Integración local | Copia aislada en `codex-linux` |
| --- | --- | --- | --- |
| DietApp | `fcba7e9e1961004fc1c3e62cd2bd8bac004d685e` | `pilot/goodsentry-dietapp` · `1039373f89d9df28b8016b1e4279ca656303efb3` | `/home/dev/projects/dietapp-goodsentry-pilot` |
| Guía Redactado | `356993b0f4c21c8ae85ae7775e148bc86f554a04` | `pilot/goodsentry-guia` · `34ab1f19a3a503a15e27d1485d6f270b4bbffc62` | `/home/dev/projects/goodsentry-pilot-guia` |

Ambas aplicaciones usan `@sentry/nextjs` y `@sentry/bun` 11.16.0, fijados en sus lockfiles. El hook `onRequestError` de Next.js captura errores del servidor. DietApp requiere `GOODSENTRY_PILOT=1`, un DSN y modo no productivo. Guía Redactado inicializa su SDK de servidor cuando se configura `SENTRY_DSN`. Ambas integraciones retiran información de la petición, usuario y breadcrumbs antes de enviar. Los dos disparadores sintéticos están en parches locales separados de los commits.

## Resultado reproducido

Partiendo de GoodSentry `b5051711fd59a2a6d9e9111b05beec3367e49f29`, una única imagen con índice OCI local `sha256:547aa063fed9e31fe55d236dcf0dd85ce2ddef580f3e9801c3220121fcd17fa7` y manifiesto amd64 `sha256:ee2a78b12824e5357c925afaba68e0f91a65756b9dcf68fdf49d83a5eb71ebc3` ejecutó `migrate` y luego sirvió el portal. Compose comprobó la salud de PostgreSQL antes de migrar. La imagen de PostgreSQL fue `postgres:18@sha256:74935e72241653ca55e0414067e6d8763aceb8a810eb51b452253ec3dcfc4336`, en un contenedor y volumen propios. Los dos proyectos tuvieron claves y rutas de DSN distintas y el campo de webhook vacío.

| Servidor real | Excepción intencional | Ocurrencia autenticada en GoodSentry |
| --- | --- | --- |
| DietApp, Next.js 16.4.4 en Bun 1.4.3 | `GET /health` devolvió 500 con `goodsentry-dietapp-pilot-20261123`. La traza local señaló `src/app/health/route.ts:3:15`. | `/projects/1/issues/1/events/dc80297aee5b481683912b8a37e4c3fa` |
| Guía Redactado, Next.js 16.1.6 en Bun 1.4.3 | `GET /api/goodsentry-pilot` devolvió 500 con `goodsentry-guia-pilot-20261122`. La traza local señaló `app/api/goodsentry-pilot/route.ts:3:13`. | `/projects/2/issues/2/events/3b5a65a192fd493f8ab2702fd0516a24` |

En el portal se abrió cada issue y ocurrencia, se leyó su marcador y se encontró el frame de servidor `GET` en el stack. El marcador y la ocurrencia estuvieron ausentes de las listas y páginas del otro proyecto. Ambas lecturas cruzadas devolvieron HTTP 404. Los dos backends se repitieron con el lanzador de entorno aislado y la telemetría de Next.js desactivada. Pasaron las comprobaciones de tipos de ambos backends. El `/health` de DietApp devolvió 204 en una ejecución de control sin el piloto. Se detuvieron los servidores y se eliminaron el portal, PostgreSQL, los logs transitorios y los DSN de la sesión.

## Reproducción por SSH

Ejecutar desde `/home/dev/projects/SentryGo` en `codex-linux`, con las copias aisladas de la tabla y Bun 1.4.3. Si faltan dependencias en una copia, ejecutar allí `bun install --frozen-lockfile`. La generación del cliente de Prisma en Guía se comprobó con `bun run prisma:generate` y una URL de base sintética en loopback, sin conexión a producción. Las comprobaciones de tipos se ejecutaron como `bun run typecheck` en DietApp y `bunx tsc --noEmit --pretty false` en Guía.

```bash
BUN_BIN=/home/dev/.local/share/mise/installs/bun/1.4.3/bin/bun
DIET=/home/dev/projects/dietapp-goodsentry-pilot
GUIA=/home/dev/projects/goodsentry-pilot-guia
DIET_PATCH=/home/dev/projects/dietapp-goodsentry-pilot-trigger.patch
GUIA_PATCH=/home/dev/projects/goodsentry-pilot-guia-trigger.patch

# Usar una subred privada libre solo si se agotaron los pools de Docker.
bash verify/pilot/portal.sh start
# Asignar a RUN_DIR la ruta impresa por start.
git -C "$DIET" apply --check "$DIET_PATCH"
git -C "$GUIA" apply --check "$GUIA_PATCH"
git -C "$DIET" apply "$DIET_PATCH"
git -C "$GUIA" apply "$GUIA_PATCH"
```

En dos sesiones SSH independientes y desde el mismo repositorio, ejecutar los dos lanzadores con las variables anteriores. Cada uno acepta únicamente el archivo privado de su proyecto y verifica el destino local antes de iniciar Next.js.

```bash
bash verify/pilot/backend.sh dietapp "$RUN_DIR" "$DIET" 3197 "$BUN_BIN"
bash verify/pilot/backend.sh guia "$RUN_DIR" "$GUIA" 3159 "$BUN_BIN"
```

Desde una tercera sesión, enviar una vez cada petición y leer el resultado del portal. Los dos HTTP 500 prueban el fallo intencional del backend. El verificador exige la lectura autenticada del evento con su stack y comprueba el aislamiento.

```bash
curl --noproxy '*' -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:3197/health
curl --noproxy '*' -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:3159/api/goodsentry-pilot
bash verify/pilot/portal.sh verify "$RUN_DIR" \
  goodsentry-dietapp-pilot-20261123 GET goodsentry-guia-pilot-20261122 GET
```

Detener ambos lanzadores con Ctrl+C, retirar los dos parches y terminar el portal.

```bash
git -C "$DIET" apply -R "$DIET_PATCH"
git -C "$GUIA" apply -R "$GUIA_PATCH"
bash verify/pilot/portal.sh stop "$RUN_DIR"
```

## Riesgos y handoff de Railway

- Los dos servidores se verificaron en modo de desarrollo. Bun 1.4.3 avisó que no soporta la inyección de `diagnostics-channel`. Se comprobó el hook de Next.js, dejando pendiente el alcance de integraciones automáticas y de errores que la propia aplicación captura y no propaga.
- El portal muestra el frame y el chunk compilado. El log local de Next.js proporcionó el archivo TypeScript y la línea. La experiencia de depuración de un build de Railway, incluida la ubicación de fuente, queda por verificar.
- La ausencia de un entorno Railway no productivo es el bloqueo verificable. Quedan pendientes la distribución de la imagen por digest, `/goodsentry migrate` como predespliegue antes de servir, la conexión privada a PostgreSQL, el origen HTTPS, la salud del servicio y la atribución desde los dos builds de Railway en un entorno autorizado. La prueba local solo valida Linux amd64.
- Para una fase posterior autorizada, habilitar primero DietApp. Su activación actual se limita al modo no productivo, por lo que requiere decidir y verificar una configuración de activación explícita para el build de destino. Confirmar destino y DSN, observar solo errores naturales si el destino es producción y revisar atribución e impacto antes de autorizar Guía Redactado. Mantener los dos proyectos sin alertas ni webhooks.
- Reversión por backend. Ante atribución incorrecta, ruido o degradación, detener el avance y restaurar la configuración anterior del SDK o retirar la activación de GoodSentry solo del backend afectado. Revertir el artefacto de ese backend si la configuración sola no basta. Para revertir el portal, recuperar el digest previo tras revisar compatibilidad del esquema. Conservar PostgreSQL y aplicar su plan de recuperación por separado si fuera necesario. [Checklist del piloto] · [Predeploy de Railway]

[Issue #7]: https://github.com/jerolan/good-sentry/issues/7
[Checklist del piloto]: ../../docs/pilot-handoff.md
[Predeploy de Railway]: https://docs.railway.com/deployments/pre-deploy-command
