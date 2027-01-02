# Estrategia de UI de Escritorio y Auditoría Técnica (`agysync`)

> Documento vivo en español para planificar, actualizar y ejecutar la evolución de `agysync` desde una herramienta exclusivamente CLI hacia una experiencia gráfica con paridad completa, sin sacrificar la filosofía del proyecto: núcleo Go puro (`CGO_ENABLED=0`), multiplataforma (Linux, Windows, macOS) y mantenimiento sostenible.

**Estado actual:** Fase 0 completada (núcleo Go preparado y descompuesto); listo para iniciar Fase 1 (`agysync ui`).

---

## 1. Visión y decisión arquitectónica

El núcleo de dominio de `agysync` ya reside en `internal/`, escrito en Go puro sin CGo. En lugar de duplicar lógica de negocio o envolver el CLI como subproceso frágil, la estrategia elegida es **híbrida por fases**:

| Fase | Objetivo | Impacto en `CGO_ENABLED=0` y CI | Resultado |
|---|---|---|---|
| **Fase 0** | Refactorización y preparación del núcleo Go (`internal/app`, `internal/doctor`, `gitrepo.Client`, `context.Context`, eventos estructurados, `OpLock`, JSON `snake_case` y descomposición de archivos grandes) | Ninguno (100% Go puro) | Núcleo desacoplado, cancelable, seguro en concurrencia y CLI intacto |
| **Fase 1** | **Web UI local embebida** (`agysync ui`): servidor HTTP estricto en `127.0.0.1` + API REST + SSE + frontend estático embebido con `//go:embed` | Ninguno (mismo binario Go, un solo runner Linux en CI) | Experiencia visual completa en navegador (o ventana `--app`) reutilizando `internal/app.Service` |
| **Fase 2** | Paridad total (editor visual `.agysyncignore`, exportador Markdown multi-selección) y **envoltorio nativo opcional con Wails** en un módulo aislado (`desktop/` con su propio `go.mod`) | Aislado en `desktop/`; `cmd/agysync` y `go install ...@latest` siguen 100% `CGO_ENABLED=0` | App nativa con ventana, diálogos de sistema y el mismo frontend de la Fase 1 |

### Por qué este enfoque frente a otras alternativas

- **Frente a Wails desde el día 1:** evita introducir dependencias nativas (`webkit2gtk` en Linux, runners de Windows/macOS y firma de binarios) antes de validar UX, contratos de API y flujos de error.
- **Frente a Fyne/Gio:** HTML/CSS/TS facilita enormemente vistas densas (tablas filtrables de conversaciones, diffs de simulación `pretend`, chips de tags y editor con validación `file:line` para `.agysyncignore`).
- **Frente a Electron/Tauri + CLI sidecar:** evita duplicar el stack en Rust o empaquetar Chromium completo (~150 MB) teniendo ya toda la lógica de dominio y sincronización en Go.

---

## 2. Matriz de paridad funcional CLI → UI

| Comando CLI | Equivalente en UI | Valor UX clave sobre la CLI |
|---|---|---|
| `init` | Asistente inicial guiado | Selector visual de carpetas para `roots`, detección automática, idioma y prueba de clonación sin editar YAML |
| `config` (`list`/`get`/`set`/`unset`) | Pantalla de Ajustes | Toggles booleanos, tags como chips, rutas con selector, aviso visual si `remote_url` difiere de `origin` |
| `status` | Dashboard principal | Estado en vivo de Antigravity (cerrado/activo), contadores locales vs repo, alertas de URIs sin mapear y reglas obsoletas |
| `push` / `pull` | Panel de sincronización | Simulación previa (`pretend`) con vista estructurada, confirmación explícita para `prune` y `prune_ignored`, barra de progreso y cancelación |
| `merge-projects` | Gestor de proyectos | Detección visual de duplicados, selección origen → destino en lista sin copiar UUIDs y conteo previo de conversaciones a mover |
| `export-md` | Exportador Markdown | Selección múltiple de conversaciones con checkboxes (`OnlyUUIDs`), toggle `include_thinking` y selector de carpeta destino |
| `restore-backup` | Historial de respaldos | Tabla ordenada por fecha con número de archivos y restauración guiada con confirmación (bloqueada si Antigravity está abierto) |
| `doctor` | Pantalla de diagnóstico | Checklist con severidad (`ok`/`warn`/`error`), progreso por base de datos y enlaces rápidos a Ajustes |
| `ignore` (`init`/`path`/`show`/`check`/`edit`) | Editor y simulador `.agysyncignore` | Edición con validación atómica `file:line`, creación desde plantilla y simulación `CheckIgnore` por OS/máquina/tags |
| `man` / `help` / `version` | Ayuda y Acerca de | Acceso integrado a documentación EN/ES y versión efectiva del binario |

---

## 3. Auditoría del código fuente y patrones de diseño

### Hallazgos detectados en la base de código

| # | Hallazgo | Ubicación previa | Riesgo para una UI | Patrón / Solución (Fase 0) |
|---|---|---|---|---|
| 1 | Monolito CLI de 2,066 líneas mezclando lógica de negocio (`doctor`, `init`, `restore-backup`, `ignore`, aviso de `origin`) con `pflag`, `bufio.Reader` y ANSI | `cmd/agysync/main.go` | Obligaría a duplicar reglas o ejecutar el CLI como subproceso | **Facade (`internal/app.Service`)** + extracción de `internal/doctor` + división de `cmd/agysync/` por subcomando |
| 2 | Inversión de capas `internal/config` → `internal/ui` (solo para validar `color`) | `internal/config/keys.go` | El paquete de configuración arrastraba detección de TTY/ANSI | Mover `NormalizeColorMode` a `internal/config` y eliminar el import de `internal/ui` |
| 3 | Sin `context.Context` ni protección ante prompts TTY en subprocesos Git | `internal/gitrepo/git.go`, `internal/syncer/*` | Un `git push/pull/clone` puede colgarse sin TTY y no se puede cancelar | **Port & Adapter (`gitrepo.Client` + `CLIClient`)** con `exec.CommandContext` y modo `NonInteractive` (`GIT_TERMINAL_PROMPT=0`) |
| 4 | Avisos escritos directamente a `io.Writer` y `ProgressEvent` sin fase tipada | `internal/syncer/brain.go`, `internal/customizations/`, `internal/syncer/engine.go` | La UI no puede distinguir avisos por código/ruta ni mapear iconos por fase sin parsear texto | **Observer / EventSink:** `ProgressEvent{Phase, Message, Current, Total}` + `WarningEvent{Code, Message, Path}` |
| 5 | Sin exclusión mutua para operaciones de larga vida | `internal/syncer`, `internal/safety` | Dos acciones simultáneas desde UI (`push` + `pull`/`merge`) pueden corromper SQLite o Git | **Operation Lock (`app.OpLock`)** en `internal/app.Service` devolviendo `ErrOperationInProgress` |
| 6 | Reportes y opciones sin etiquetas `json` | `internal/syncer`, `internal/projects`, `internal/safety`, `internal/customizations`, `internal/ignore`, `internal/config` | Serialización HTTP/Wails en `PascalCase` inconsistente con `internal/store` | Etiquetas explícitas `json:"..."` en `snake_case` |
| 7 | Filtro único `OnlyUUID` y ausencia de listado público de conversaciones | `internal/syncer/push.go`, `internal/syncer/pull.go` | La UI con checkboxes necesita listar conversaciones y operar sobre varios UUIDs | `OnlyUUIDs []string` (compatible con `OnlyUUID`) + `ListLocalConversationsContext` |
| 8 | Monolito `customizations.go` (1,454 líneas) y parseo `file://` duplicado | `internal/customizations/customizations.go`, `internal/config/config.go` | Dificulta mantenimiento y pruebas focalizadas | **SRP:** dividir `internal/customizations/` en 5 archivos cohesivos; reutilizar `pathmap.ParseFileURI` en `config.SuggestRoots` |

### Arquitectura objetivo en capas

```mermaid
flowchart TD
    CLI["cmd/agysync (Adaptador CLI + Renderers)"]
    WEB["Fase 1: internal/webui (HTTP 127.0.0.1 + SSE)"]
    WAILS["Fase 2: desktop/ (Bindings Wails)"]

    APP["internal/app (Facade Service + OpLock + Hooks)"]

    DOC["internal/doctor"]
    SYNC["internal/syncer (Engine)"]
    CFG["internal/config"]
    SAF["internal/safety"]
    IGN["internal/ignore"]

    GIT["internal/gitrepo (Client Interface + CLIClient)"]
    CUST["internal/customizations (types/push/pull/status/helpers)"]
    PROJ["internal/projects"]
    STORE["internal/store"]
    PMAP["internal/pathmap"]

    CLI --> APP
    WEB -.-> APP
    WAILS -.-> APP

    APP --> DOC
    APP --> SYNC
    APP --> CFG
    APP --> SAF
    APP --> IGN
    APP --> GIT

    DOC --> GIT
    DOC --> STORE
    DOC --> CUST
    DOC --> SAF
    DOC --> IGN
    DOC --> PMAP

    SYNC --> GIT
    SYNC --> STORE
    SYNC --> CUST
    SYNC --> PROJ
    SYNC --> SAF
    SYNC --> IGN
    SYNC --> PMAP

    CFG --> PMAP
```

### Invariantes que no se rompen

- `internal/ignore` permanece como paquete hoja solo con biblioteca estándar (sin importar otros paquetes internos).
- `cmd/agysync` mantiene exactamente la misma superficie de flags, colores Portage, spinner en `stderr`, i18n EN/ES, códigos de salida (`0`, `1`, `2`) y sincronización documental (`README.md`, `README.es.md`, `docs/man/`).
- El binario principal compila con `CGO_ENABLED=0` para Linux, Windows, macOS y FreeBSD.

---

## 4. Riesgos específicos de `agysync` y mitigaciones

1. **Autenticación de Git sin TTY:**
   - *Riesgo:* lanzar la app desde el menú del escritorio sin TTY (y a veces sin `SSH_AUTH_SOCK` o con `PATH` reducido) puede hacer que `git push/pull` se bloquee indefinidamente esperando credenciales.
   - *Mitigación:* `gitrepo.NewCLIClient(true)` inyecta `GIT_TERMINAL_PROMPT=0` y usa `context.Context` para fallar rápido y permitir cancelación; la UI debe mostrar diagnóstico claro y guía para `ssh-agent` / credential helpers.
2. **Detección en vivo de Antigravity y concurrencia:**
   - *Riesgo:* el usuario puede abrir Antigravity mientras la UI está abierta o pulsar dos acciones mutadoras seguidas.
   - *Mitigación:* sondeo ligero periódico de `AntigravityStatus(ctx)` para la UI, re-verificación obligatoria en el backend antes de ejecutar `Pull`/`MergeProjects`/`RestoreBackup`, y exclusión mutua mediante `app.OpLock`.
3. **Seguridad del servidor local (`agysync ui`):**
   - *Riesgo:* al exponer mutaciones sobre archivos y repositorios locales vía HTTP, otra pestaña del navegador podría intentar CSRF o DNS rebinding.
   - *Mitigación:* enlazar exclusivamente en `127.0.0.1` con puerto efímero, token aleatorio por sesión (header o cookie `HttpOnly; SameSite=Strict`) y validación estricta de encabezados `Host` y `Origin`.
4. **Distribución y firma de binarios nativos (Fase 2):**
   - *Riesgo:* macOS Gatekeeper y Windows SmartScreen bloquean o advierten sobre ejecutables sin firma/notarización; en Linux, `webkit2gtk` puede variar según distribución.
   - *Mitigación:* mantener `agysync ui` como vía universal sin CGo y aislar Wails en `desktop/` con su propio `go.mod` y workflow de release separado.
5. **Costo de mantenimiento:**
   - *Riesgo:* sumar una interfaz gráfica añade un quinto frente a sincronizar junto con CLI y docs EN/ES.
   - *Mitigación:* concentrar toda regla de negocio y validación en `internal/app`, `internal/syncer`, `internal/doctor` e `internal/config`, y mantener los adaptadores (CLI / Web / Wails) estrictamente declarativos.

---

## 5. Roadmap y checklist ejecutable

### Fase 0 — Preparación del núcleo Go y descomposición estructural
- [x] Respaldar estrategia y auditoría en `docs/architecture/desktop-ui-strategy.md`.
- [x] Romper inversión `internal/config` → `internal/ui` (`NormalizeColorMode`) y reutilizar `pathmap.ParseFileURI`.
- [x] Añadir etiquetas JSON `snake_case` consistentes en modelos de `config`, `safety`, `projects`, `ignore`, `customizations`, `syncer` y `doctor`.
- [x] Introducir interfaz `gitrepo.Client`, `CLIClient` con `context.Context` y modo `NonInteractive` (`GIT_TERMINAL_PROMPT=0`).
- [x] Descomponer `internal/customizations/customizations.go` en `types.go`, `push.go`, `pull.go`, `status.go` y `helpers.go` (+ `OnWarning`).
- [x] Evolucionar `internal/syncer`: `ProgressEvent.Phase`, `WarningEvent`/`OnWarning`, `Engine.Git`, métodos `*Context`, `OnlyUUIDs []string` y `ListLocalConversationsContext`.
- [x] Extraer lógica de diagnóstico de `cmdDoctor` hacia `internal/doctor` con streaming `OnItem`.
- [x] Crear fachada `internal/app` (`OpLock`, `Service`, config con `RemoteMismatch`, ops, `IgnoreRead`/`IgnoreSaveAndValidate`).
- [x] Dividir `cmd/agysync/main.go` en adaptadores delgados por subcomando preservando 100% la salida y códigos de error del CLI.
- [x] Verificar con `GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null go test -v -race ./...`, `go vet` multi-OS (`CGO_ENABLED=0` en FreeBSD) y `make build-all`.

### Fase 1 — Web UI local embebida (`agysync ui`)
- [ ] Definir transporte HTTP JSON + SSE sobre `127.0.0.1` en `internal/webui` usando `app.Service` con `NonInteractiveGit: true`.
- [ ] Implementar seguridad loopback: puerto efímero, token efímero por sesión y validación de `Host`/`Origin`.
- [ ] Construir frontend (Svelte/React + TypeScript) compilado a assets estáticos embebidos con `//go:embed`.
- [ ] Entregar las 5 pantallas core:
  - [ ] Dashboard (`status` + polling de Antigravity + acciones `push`/`pull` con `pretend` y cancelación).
  - [ ] Asistente inicial y Ajustes (`init` + `config`).
  - [ ] Diagnóstico (`doctor` con streaming SSE).
  - [ ] Historial de respaldos (`restore-backup`).
  - [ ] Gestor de proyectos (`merge-projects`).
- [ ] Añadir subcomando `agysync ui` y actualizar documentación bilingüe (`README.md`, `README.es.md`, man pages EN/ES) en ese PR.

### Fase 2 — Paridad total y envoltorio de escritorio nativo (Wails)
- [ ] Añadir editor visual y simulador `.agysyncignore` (`IgnoreRead`, `IgnoreSaveAndValidate`, `IgnoreCheck`).
- [ ] Añadir exportador Markdown selectivo (`ListConversations` + `OnlyUUIDs`).
- [ ] Crear módulo aislado `desktop/` con su propio `go.mod` usando Wails y reutilizando el frontend estático de Fase 1 + diálogos nativos de selección de carpeta.
- [ ] Configurar pipeline de empaquetado/publicación separado para artefactos de escritorio (Linux/Windows/macOS).
