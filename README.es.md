# `agysync`

**Idioma:** [English](README.md) | Español

Herramienta CLI multiplataforma escrita en **Go** (`CGO_ENABLED=0`, un solo binario estático sin dependencias de runtime) para **respaldar y sincronizar conversaciones de Google Antigravity** entre **Linux, Windows y macOS** usando un **repositorio privado de GitHub**.

Te permite lograr dos cosas al mismo tiempo:
1. **Retomar tus conversaciones directamente dentro de Antigravity** en otro equipo o sistema operativo (conservando bases SQLite, artefactos de `brain/`, anotaciones, proyectos y búsqueda FTS5).
2. **Mantener un archivo legible en Markdown** (`archive/`) que puedes consultar y buscar desde GitHub web o cualquier editor de texto.

> [!CAUTION]
> **Privacidad:** El repositorio donde sincronices tus conversaciones (`remote_url`) debe ser **SIEMPRE PRIVADO**. Los transcripts y archivos de `brain/` suelen contener fragmentos de código, rutas locales y contexto de trabajo sensible.

---

## Por qué usar `agysync` en lugar de sincronizar carpetas directamente

Sincronizar `~/.gemini/antigravity` directamente con Dropbox, OneDrive, Syncthing o Git sin procesamiento provoca dos problemas graves:
1. **Corrupción o pérdida silenciosa en SQLite (`WAL`):** Tanto `conversations/<uuid>.db` como el índice global `conversation_summaries.db` usan SQLite en modo WAL (`-wal`/`-shm`). Sobreescribir `conversation_summaries.db` entre equipos oculta las conversaciones que ya existían en la otra máquina.
2. **Rutas absolutas incompatibles entre sistemas operativos:** Una URI de Linux como `file:///home/user/projects/...` no coincide con `file:///C:/Users/user/Projects/...` en Windows, ni dentro de JSON/SQLite ni dentro de los blobs binarios protobuf (`raw_summary` y `trajectory_metadata_blob`).

`agysync` resuelve ambos problemas por diseño:
- **Snapshots consistentes sin tocar tus archivos activos:** Usa `VACUUM INTO` seguido de `PRAGMA integrity_check` durante `push`.
- **Fusión estrictamente aditiva:** Nunca sobreescribe `conversation_summaries.db` completo; realiza `UPSERT` por `conversation_id` comparando `last_modified_time` y actualiza `conversations_fts` solo para los hilos importados.
- **Traducción portable de rutas y protobufs:** Normaliza rutas mediante `roots` configurables por equipo (`agysync://root/...`) y reescribe los campos binarios protobuf (`protowire`) validando su integridad al terminar.
- **Deduplicación inteligente de proyectos:** Si un mismo repositorio existe en Linux y Windows con distinto `project_id`, reutiliza el ID local para evitar proyectos duplicados.
- **Guardias de seguridad integradas:** Bloquea `pull` si Antigravity está abierto (`daemon/*.json`) y crea un **respaldo automático `pre-sync`** antes de modificar archivos locales.
- **Sin Git LFS:** Guarda los snapshots SQLite sin pre-comprimir para que Git aplique compresión zlib (~70%) y deltas binarios sin consumir la cuota mensual de 1 GB de GitHub Free LFS.

---

## Qué se sincroniza vs. qué se queda en local

| Elemento | ¿Se sincroniza? | Notas |
| :--- | :---: | :--- |
| `conversations/<uuid>.db` | **Sí** | Snapshot limpio sin `-wal`/`-shm`, con `trajectory_metadata_blob` traducido |
| `annotations/<uuid>.pbtxt` | **Sí** | Títulos, estado fijado y timestamps de lectura |
| `conversation_summaries.db` + `conversations_fts` | **Sí (merge aditivo)** | Exportado por UUID a `summary.json` + `fts.json`; fusionado sin borrar chats locales |
| `~/.gemini/config/projects/*.json` | **Sí (deduplicado)** | `folderUri` normalizado; omite listas `permissionGrants` específicas de cada equipo |
| `~/.gemini/GEMINI.md` y `AGENTS.md` | **Sí (aditivo)** | Reglas globales portables; nunca sobreescribe cambios locales más recientes |
| `~/.gemini/config/skills/` y `skills.json` | **Sí (aditivo)** | Skills globales; conserva skills propios de cada equipo y omite `node_modules`/`.git` |
| Inventario de plugins instalados (`plugins-installed.json`) | **Sí (solo lectura)** | Inventario informativo por máquina (no copia binarios ni modifica `plugins/`) |
| `~/.gemini/config/mcp_config.json` | **Opcional (`false` por defecto)** | Desactivado por defecto porque suele incluir rutas o tokens del SO; activable con `include_mcp_config: true` |
| `brain/<uuid>/` (artefactos, `scratch/`, `.user_uploaded/`, `.system_generated/logs/`) | **Sí** | Excluye `browser_sandbox/`, `*.lock`, archivos mayores a `max_file_size_mb` (40 MB) y `.system_generated/steps/` por defecto |
| Archivo legible `archive/<proyecto>/<fecha>-<titulo>-<uuid8>.md` | **Sí** | Generado automáticamente desde `transcript_full.jsonl` |
| `config.json`, `plugins/` (binarios), `installation_id`, `antigravity_state.pbtxt`, `daemon/`, `presence/`, `cache/`, `crashes/`, `log/`, `persistent_terminals/` | **No** | Estado efímero o específico de cada máquina |
| `agyhub_summaries_proto.pb` | **No** | Caché local de interfaz (respaldado en `pre-sync`; limpiable bajo demanda con `--refresh-hub-cache`) |

---

## Requisitos previos

- **En cada equipo donde ejecutes `agysync` (Linux, Windows o macOS):** Tener [`git`](https://git-scm.com/) instalado y autenticado con tu cuenta de GitHub (por SSH o credential helper HTTPS). No hace falta instalar Go ni SQLite en las máquinas destino.
- **Para compilar desde el código fuente:** Go 1.26 o superior.

---

## Instalación y compilación

### Opción 1: Instalar directamente con Go (`go install`)

```bash
go install github.com/bgaitanc/agysync/cmd/agysync@latest
```

### Opción 2: Compilar desde el código fuente (incluyendo compilación cruzada)

```bash
# Compilar solo para este equipo -> ./bin/agysync
make build

# Compilar e instalar directamente en GOBIN (o $(go env GOPATH)/bin)
make install

# O copiar manualmente el binario local a tu PATH (por ejemplo ~/bin o /usr/local/bin)
cp bin/agysync ~/bin/agysync

# Cross-compilar binarios para Linux, Windows (.exe) y macOS -> ./dist/
make build-all
```

Esto genera los siguientes binarios en `dist/`:
- `agysync-linux-amd64`
- `agysync-windows-amd64.exe` (cópialo a una carpeta en Windows, ej. `C:\Tools\agysync.exe`, y agrégalo al `PATH`)
- `agysync-darwin-arm64` (Apple Silicon)
- `agysync-darwin-amd64` (Intel macOS)

### Opción 3: GitHub Actions / Releases

El workflow [`.github/workflows/build.yml`](.github/workflows/build.yml) ejecuta las pruebas en Ubuntu y Windows en cada `push` y `pull_request`, y al publicar un tag `v*` sube automáticamente los binarios precompilados y `SHA256SUMS.txt` a GitHub Releases.

### Página de manual (Linux / macOS)

```bash
# Instalar las páginas de manual agysync(1) en inglés y español desde fuentes (usa PREFIX para instalación local)
make install-man
make install-man PREFIX=~/.local

# Consultar la página instalada
man agysync
man -L es agysync

# Leer la página de manual embebida directamente desde el binario (formateo automático en TTY, incluido Windows)
agysync man
agysync man -l es

# Imprimir el código roff crudo (pipes, redirecciones o --raw)
agysync man --raw > agysync.1
```

---

## Configuración (`config.yaml`)

`agysync` guarda su configuración de forma local en cada equipo (fuera del repositorio sincronizado):
- **Linux:** `~/.config/agysync/config.yaml` (respeta `$XDG_CONFIG_HOME`)
- **Windows:** `%APPDATA%\agysync\config.yaml`
- **macOS:** `~/Library/Application Support/agysync/config.yaml`

*(También puedes indicar otra ruta mediante la variable de entorno `AGYSYNC_CONFIG` o `-c, --config <ruta>`. Para ajustar el idioma o el modo de color del CLI solo en una ejecución sin modificar `config.yaml`, usa `-l, --lang <en|es|auto>` / `AGYSYNC_LANG` o `--color <auto|always|never>` / `AGYSYNC_COLOR` (`NO_COLOR` también desactiva `auto`); para guardar cambios permanentes en `config.yaml`, usa `agysync config set language <en|es|auto>`, `agysync config set color <auto|always|never>` o `agysync init`.)*

### Ejemplo en Linux

```yaml
machine_name: linux-workstation
tags:
  - personal
  - desktop
language: auto
color: auto
gemini_dir: /home/user/.gemini
antigravity_dir: /home/user/.gemini/antigravity
config_dir: /home/user/.gemini/config
repo_path: /home/user/.local/share/agysync/data
remote_url: git@github.com:<your-username>/antigravity-sync-data.git
branch: main
backup_dir: /home/user/.gemini/antigravity-pre-sync-backups
roots:
  projects: /home/user/projects
  work: /home/user/work
  home: /home/user
sync:
  include_step_outputs: false
  include_thinking_in_md: false
  max_file_size_mb: 40
  keep_pre_sync_backups: 10
  include_global_rules: true
  include_global_skills: true
  include_plugins_manifest: true
  include_mcp_config: false
```

### Ejemplo equivalente en Windows

```yaml
machine_name: windows-pc
tags:
  - personal
  - gaming
language: auto
color: auto
gemini_dir: C:\Users\user\.gemini
antigravity_dir: C:\Users\user\.gemini\antigravity
config_dir: C:\Users\user\.gemini\config
repo_path: C:\Users\user\AppData\Local\agysync\data
remote_url: git@github.com:<your-username>/antigravity-sync-data.git
branch: main
backup_dir: C:\Users\user\.gemini\antigravity-pre-sync-backups
roots:
  projects: C:\Users\user\Projects
  work: C:\Users\user\Work
  home: C:\Users\user
sync:
  include_step_outputs: false
  include_thinking_in_md: false
  max_file_size_mb: 40
  keep_pre_sync_backups: 10
  include_global_rules: true
  include_global_skills: true
  include_plugins_manifest: true
  include_mcp_config: false
```

> [!IMPORTANT]
> **La regla de oro de `roots`:** Los **nombres de las claves** (`projects`, `work`, `home`, etc.) deben coincidir en todas tus máquinas, mientras que sus **valores** cambian según la ruta real de cada sistema operativo. `agysync` aplica coincidencia por prefijo más largo (*longest-prefix match*), de modo que `projects` siempre tiene prioridad sobre `home`.

---

## Protocolo recomendado para la primera sincronización (Linux ↔ Windows / macOS)

Si ya tienes conversaciones previas en el **Equipo A (por ejemplo Linux)** y también en el **Equipo B (por ejemplo Windows)**, sigue este orden paso a paso para sincronizar sin riesgo:

### 1. Crea un repositorio privado vacío en GitHub
Por ejemplo `antigravity-sync-data` (déjalo vacío sin README ni licencia inicial, o con rama `main`).

### 2. Configura y sube primero desde el Equipo A (Linux)
```bash
agysync init
agysync doctor
agysync push
```
Comprueba en GitHub web que se crearon `conversations/`, `projects/` y los archivos legibles en `archive/`. *(Este paso es estrictamente de **solo lectura** sobre tu carpeta `~/.gemini/` local.)*

### 3. Configura y respalda el Equipo B (Windows) **ANTES** de hacer `pull`
En Windows:
1. **Cierra Antigravity por completo** (IDE, App 2.0 y CLI).
2. Ejecuta `agysync.exe init` y configura tus `roots` equivalentes (`projects=C:\Users\user\Projects`, etc.).
3. Ejecuta `agysync.exe doctor`.
4. Ejecuta **`agysync.exe push` PRIMERO**:
   ```powershell
   agysync.exe push
   ```
   Así respaldas tus conversaciones actuales de Windows en el repositorio privado antes de escribir un solo byte en local.

### 4. Haz una prueba controlada en el Equipo B
1. Simula primero el `pull` sin modificar nada:
   ```powershell
   agysync.exe pull --pretend
   ```
   Verifica que tus chats de Windows aparezcan como omitidos (`skip_local_newer` / `skip_unchanged`), los proyectos compartidos como deduplicados y los chats del Equipo A como `import`.
2. Importa **una sola conversación de prueba** (usando los primeros 8 caracteres de su UUID):
   ```powershell
   agysync.exe pull --only a1b2c3d4
   ```
   *(`agysync` creará automáticamente un respaldo `pre-sync` antes de escribir.)*
3. Abre Antigravity en Windows y confirma que:
   - Todos tus chats originales de Windows siguen intactos.
   - El chat importado del Equipo A aparece y se puede retomar. *(Si un chat no apareciera en la barra lateral por caché antiguo, cierra Antigravity y ejecuta `agysync.exe pull --only a1b2c3d4 --force-overwrite --refresh-hub-cache`.)*

### 5. Sincronización completa
Cierra Antigravity en Windows y ejecuta:
```powershell
agysync.exe pull
```
Luego en Linux (con Antigravity cerrado) ejecuta:
```bash
agysync pull
```
A partir de este momento, ambos equipos comparten todo el historial de conversaciones.

---

## Uso diario y referencia de comandos

```bash
# Flujo habitual al cambiar de equipo:
# 1. Al terminar en Equipo A:
agysync push

# 2. Al empezar en Equipo B (con Antigravity cerrado):
agysync pull
```

### Comandos disponibles

- **`agysync init`**
  Crea `config.yaml` detectando rutas por defecto y sugiriendo `roots` a partir de `projects/*.json`.
  Flags: `-r, --remote <url>`, `-m, --machine <nombre>`, `-p, --repo-path <ruta>`, `-b, --branch <rama>`, `-a, --antigravity-dir <ruta>`, `-d, --config-dir <ruta>`, `-y, --non-interactive`, `-f, --force`.

- **`agysync config <list | get | set | unset>`**
  Consulta o modifica ajustes en un `config.yaml` existente usando claves con notación de punto (`machine_name`, `tags`, `language`, `roots.<nombre>`, `sync.include_mcp_config`, etc.):
  - `list`: muestra todos los ajustes efectivos en formato `clave=valor`.
  - `get <clave>`: imprime el valor actual de `<clave>`.
  - `set <clave> <valor>` (o `set <clave>=<valor>`): valida y guarda un nuevo valor (`unset` elimina `roots.<nombre>`, limpia `remote_url` / `tags` o restablece el valor por defecto en el resto de claves; cambiar `remote_url` solo actualiza `config.yaml` y muestra un aviso si el remoto `origin` de Git existente difiere).
  ```bash
  agysync config list
  agysync config set tags personal,desktop
  agysync config set language es
  agysync config set sync.include_mcp_config true
  agysync config set roots.work /home/user/work
  agysync config unset roots.work
  ```

- **`agysync ignore <init | path | show | check | edit>`**
  Gestiona reglas compartidas (`<repo_path>/.agysyncignore`) y locales opcionales (`<config_dir>/.agysyncignore`) de alcance por entorno y exclusión:
  - `init`: crea una plantilla comentada de `.agysyncignore` (`-L, --local`, `-f, --force`).
  - `path`: imprime la ruta resuelta en `stdout` sin formato (`-L, --local`).
  - `show`: muestra el entorno activo (`os`, `families`, `machine`, `tags`) y las reglas numeradas (`-L, --local`).
  - `check`: evalúa las reglas sobre elementos locales y del repo explicando `archivo:línea` y herencia (`-s, --os <so>`, `-m, --machine <nombre>`, `-t, --tag <etiqueta>`, `-a, --all`).
  - `edit`: abre `.agysyncignore` en `$VISUAL` / `$EDITOR` y valida la sintaxis al salir (`-L, --local`).

- **`agysync status`**
  Muestra en solo lectura si Antigravity está abierto, cuántas conversaciones están solo en local, solo en el repo o más recientes, conteo de filtrados o copias antiguas de `.agysyncignore`, y si hay URIs sin raíz mapeada.
  Flags: `-I, --no-ignore`.

- **`agysync push`**
  Toma snapshots consistentes (`VACUUM INTO`), traduce rutas y protobufs, actualiza `archive/*.md`, exporta proyectos y hace `git commit` + `git push`. Omite automáticamente las conversaciones sin cambios y los elementos filtrados por `.agysyncignore`.
  Flags:
  - `-o, --only <uuid>`: procesa solo una conversación (acepta UUID completo o prefijo único).
  - `-p, --pretend`: muestra qué se exportaría sin escribir nada.
  - `-P, --prune`: elimina del repositorio de sincronización conversaciones, archivos `.md` archivados, proyectos, skills, reglas globales y `mcp_config.json` (si está habilitado) borrados localmente, y registra tombstones en `deletions.json` (protege elementos excluidos por `.agysyncignore`; se puede previsualizar con `--pretend`; incompatible con `--only`).
  - `--prune-ignored`: retira del repositorio copias previas de elementos `[ignore]` sin tocar archivos locales ni crear tombstones (nunca elimina `[only]`/`[exclude]`; previsualizable con `--pretend`; incompatible con `--only`).
  - `-I, --no-ignore`: ignora temporalmente las reglas `.agysyncignore` en esta ejecución.
  - `-G, --no-git-push`: hace commit local en `repo_path` sin ejecutar `git push`.
  - `-t, --include-thinking`: incluye bloques `<details>` con el razonamiento en los `.md`.
  - `-f, --force`: re-exporta aunque no hayan cambiado la fecha ni el número de pasos.
  - `-m, --message "..."`: mensaje de commit personalizado.

- **`agysync pull`**
  Importa de forma aditiva conversaciones nuevas o más recientes (incluyendo renombres de título/anotación y cambios de nombre en proyectos existentes, preservando permisos y rutas locales). **Falla inmediatamente si Antigravity está en ejecución.** Crea un respaldo `pre-sync` automático antes de escribir.
  Flags:
  - `-o, --only <uuid>`: importa solo una conversación.
  - `-p, --pretend`: muestra exactamente qué se importaría, renombraría, deduplicaría, filtraría o eliminaría sin tocar `~/.gemini/`.
  - `-P, --prune`: propaga a este equipo las eliminaciones registradas en `deletions.json` sin tocar elementos locales no subidos, ediciones locales más recientes ni copias fuera de alcance, con recuperación completa mediante respaldo `pre-sync` vía `restore-backup` (incompatible con `--only`).
  - `--prune-ignored`: elimina copias locales de elementos fuera de alcance (`[only:...]` / `[exclude:...]`) tras crear un respaldo `pre-sync` (nunca borra elementos `[ignore]`; incompatible con `--only`).
  - `-I, --no-ignore`: ignora temporalmente las reglas `.agysyncignore` en esta ejecución.
  - `-B, --no-backup`: omite el respaldo automático `pre-sync`.
  - `-f, --force-overwrite`: sobreescribe aunque la versión local tenga un `last_modified_time` más reciente.
  - `-r, --refresh-hub-cache`: elimina `agyhub_summaries_proto.pb` (respaldado previamente) para que Antigravity regenere el caché de interfaz desde `conversation_summaries.db`.

- **`agysync merge-projects [opciones] <origen> <destino>`**
  Lista proyectos locales con el conteo de conversaciones y marcas de carpetas duplicadas, o fusiona de forma segura un proyecto duplicado en otro proyecto destino (reescribiendo metadatos SQLite, `raw_summary` y nombres de proyecto en FTS5 con respaldo `pre-sync` automático, limpiando `agyhub_summaries_proto.pb` y registrando un tombstone de fusión en `repo_path`). **Falla inmediatamente si Antigravity está en ejecución** salvo con `--list` o `--pretend`.
  Flags:
  - `-L, --list`: lista proyectos locales, conteo de conversaciones y marcas `[DUP]` (solo lectura).
  - `-n, --name <nombre>`: renombra el proyecto destino durante la fusión.
  - `-p, --pretend`: simula la fusión sin modificar archivos locales ni `repo_path`.
  - `-B, --no-backup`: omite el respaldo automático `pre-sync`.
  - `-R, --no-repo-cleanup`: no elimina el proyecto origen ni registra tombstone de fusión en `repo_path`.

- **`agysync export-md`**
  Exporta conversaciones locales a archivos Markdown sin necesidad de repositorio ni Git.
  Flags: `-d, --out <dir>` (por defecto `./agysync-markdown-export`), `-o, --only <uuid>`, `-t, --include-thinking`, `-I, --no-ignore`.

- **`agysync restore-backup [list | <timestamp> | latest]`**
  Lista los respaldos automáticos `pre-sync` o revierte `~/.gemini/antigravity` y `projects/` al estado exacto previo a un `pull` (eliminando también archivos creados durante ese `pull`, salvo que pases `-k, --keep-created`).

- **`agysync doctor`**
  Verifica la instalación de `git`, sintaxis de `config.yaml`, estado del daemon de Antigravity, integridad (`PRAGMA integrity_check`) de `conversation_summaries.db` y cada `conversations/*.db`, cobertura de `roots` y conexión al remoto de GitHub.

- **`agysync ui [opciones]`**
  Inicia la interfaz web local embebida (Vue 3) únicamente en `127.0.0.1` con token aleatorio de sesión (cookie `HttpOnly; SameSite=Strict`), validación estricta de `Host`/`Origin`/CSRF y progreso en vivo por Server-Sent Events (SSE) con cancelación. Ofrece paridad completa con la CLI: Panel de sincronización (`status`, `push`, `pull` con vista previa `pretend`, búsqueda y selección múltiple por dirección), asistente inicial y Ajustes (`init`, `config`), editor de `.agysyncignore` con validación atómica `file:line` y simulador (`ignore`), exportador Markdown multi-selección (`export-md`), Diagnóstico (`doctor`), Respaldos (`restore-backup`), Gestor de proyectos (`merge-projects`) y visor integrado de Ayuda y manual (`man`).
  - `--port <puerto>`: Puerto TCP local en `127.0.0.1` (`0` = puerto efímero aleatorio, por defecto).
  - `-n, --no-open`: Imprime la URL autenticada sin abrir el navegador predeterminado automáticamente.

- **`agysync man [opciones]`**
  Muestra la página de manual `agysync(1)` embebida, respetando `-l, --lang` y `AGYSYNC_LANG`. En terminales interactivas abre `man(1)` si está disponible o usa el renderizador roff y paginador integrado (`$PAGER`, `less` o `more` en Windows). En pipes o redirecciones imprime el código roff crudo sin códigos ANSI.
  - `-r, --raw`: Imprime el código roff crudo en `stdout` sin formatear ni paginar.

- **`agysync version`**
  Muestra la versión, sistema operativo y arquitectura del binario (también `-v, --version`).

*(Todos los subcomandos aceptan los flags globales `-c, --config <ruta>`, `-l, --lang <en|es|auto>`, `--color <auto|always|never>` (también `y`/`n`; detecta TTY automáticamente y respeta `NO_COLOR`) y `-h, --help` antes o después del subcomando. En Windows también se acepta `/?` como alias de `--help`. Los flags cortos pueden agruparse al estilo POSIX, por ejemplo `agysync push -pP`, `agysync pull -fPr` o `agysync push -ftm "quick sync"`.)*

---

## Alcance por entorno y reglas de exclusión (`.agysyncignore`)

Usa `.agysyncignore` cuando un proyecto, conversación, skill o archivo de personalización solo aplique a ciertos sistemas operativos o máquinas, o cuando no deba respaldarse nunca.

Se admiten dos archivos (cargados en orden; la última regla coincidente gana, igual que en `.gitignore`):
1. **Compartido (versionado en Git):** `<repo_path>/.agysyncignore` — viaja automáticamente a todas tus máquinas.
2. **Override local opcional:** `<config_dir>/.agysyncignore` (junto a `config.yaml`, nunca se sube a Git) — sobrescribe reglas compartidas u oculta elementos locales sin nombrarlos en el repositorio.

### Guía rápida para empezar

```bash
# 1. Actualiza agysync en cada máquina
go install github.com/bgaitanc/agysync/cmd/agysync@latest

# 2. (Opcional) Asigna etiquetas de perfil a este equipo
agysync config set tags personal,desktop

# 3. Crea la plantilla comentada en el repo de datos (o añade --local)
agysync ignore init

# 4. Edita las reglas con $VISUAL / $EDITOR (la sintaxis se valida al salir)
agysync ignore edit

# 5. Prueba las reglas y simula otros sistemas operativos antes de sincronizar
agysync ignore check
agysync ignore check --os windows
agysync ignore check --os macos
agysync ignore check --os freebsd

# 6. Publica .agysyncignore en el repositorio
agysync push -p
agysync push

# 7. Sincroniza en tus otras máquinas (con Antigravity cerrado)
agysync pull -p
agysync pull

# 8. (Opcional) Limpia copias locales de ítems restringidos a otro SO (con backup previo)
agysync pull --prune-ignored -p
agysync pull --prune-ignored

# 9. (Opcional) Retira del repo copias previas de ítems añadidos luego bajo [ignore]
agysync push --prune-ignored -p
agysync push --prune-ignored
```

### Secciones y semántica

| Sección | Regla positiva (`patrón`) | Excepción (`!patrón`) |
| :--- | :--- | :--- |
| `[ignore]` *(defecto)* | Omite `push`, `archive/` y `pull` en todos lados | Vuelve a incluir en todos lados |
| `[only:<expr>]` | Sincroniza donde `<expr>` coincida; `out_of_scope` en el resto | Vuelve a incluir en todos lados |
| `[exclude:<expr>]` | `out_of_scope` donde `<expr>` coincida; sincroniza en el resto | Vuelve a incluir en todos lados |

### Selectores de entorno y prefijos de entidad

| Tipo | Sintaxis | Notas |
| :--- | :--- | :--- |
| SO (`runtime.GOOS`) | `linux`, `darwin` (`macos`), `windows` (`win`), `freebsd`, `openbsd`, `netbsd`, `dragonfly` | También acepta `solaris`, `illumos`, `aix`, `plan9`, `android` |
| Familias de SO | `bsd`, `unix` | `bsd` agrupa FreeBSD/OpenBSD/NetBSD/DragonFly; `unix` cubre Linux/macOS/BSD/etc. |
| Identidad / tags | `machine:<glob>`, `tag:<nombre>` | Coincide con `machine_name` y las `tags` opcionales de `config.yaml` |
| Operadores booleanos | `,` (OR), `+` (AND), `!` (NOT) | Ejemplo: `[only:linux+tag:work]` o `[only:unix+!macos]` |
| Proyectos | `project:<nombre\|id\|glob>` | Sus conversaciones heredan la regla automáticamente |
| Conversaciones | `conv:<uuid\|prefijo\|glob>`, `title:<glob>` | Las reglas directas sobrescriben la herencia del proyecto |
| Rutas | `path:<glob>` | Coincide con URIs portables `agysync://root/...` y rutas locales (soporta `**`) |
| Personalizaciones | `skill:<nombre\|glob>`, `file:<ruta\|glob>` | `file:` cubre `GEMINI.md`, `AGENTS.md`, `mcp_config.json`, `skills/**` |

### Ejemplo de `.agysyncignore`

```ini
# No respaldar ni bajar en ningún equipo
[ignore]
project:scratch-*
title:temp debug*

# Respaldar en Linux; proteger contra push --prune en Windows/macOS
[only:linux]
project:linux-tools
skill:linux-packaging

# Sincronizar en Linux y cualquier BSD
[only:linux,bsd]
project:unix-scripts

# Sincronizar en todos lados salvo Windows, rescatando una conversación
[exclude:windows]
project:posix-dotfiles
!conv:deadbeef
```

### Elementos ya existentes y garantías de seguridad

- **Evaluación retroactiva:** Las reglas aplican de inmediato sobre proyectos, conversaciones y skills ya existentes en el siguiente `status`, `push`, `pull` o `ignore check`.
- **Protección frente a `push --prune`:** Los elementos `out_of_scope` o `ignore` nunca se podan del repositorio Git aunque no existan en otra máquina.
- **No destructivo por defecto:** Cambiar `.agysyncignore` nunca borra copias locales ni del repositorio durante `pull`, `pull --prune`, `push` o `push --prune` normales.
- **Limpieza simétrica opt-in:** `pull --prune-ignored` elimina copias **locales** de elementos `out_of_scope` (con respaldo `pre-sync` previo; nunca borra `[ignore]`). Por su parte, `push --prune-ignored` retira del **repositorio** copias antiguas de elementos `[ignore]` sin tocar archivos locales ni crear tombstones (los commits anteriores de Git aún conservan versiones previas).

---

## Estructura del repositorio de datos en GitHub

```text
antigravity-sync-data/
├── .gitattributes
├── .agysyncignore
├── manifest.json
├── deletions.json
├── archive/
│   └── <proyecto>/
│       └── 2026-01-15-api-refactor-a1b2c3d4.md
├── customizations/
│   ├── metadata.json
│   ├── plugins-installed.json
│   ├── rules/
│   │   ├── GEMINI.md
│   │   └── AGENTS.md
│   └── skills/
│       └── <skill-name>/
│           └── SKILL.md
├── projects/
│   ├── metadata.json
│   └── <project_id>.json
└── conversations/
    └── <uuid>/
        ├── conversation.db
        ├── annotation.pbtxt
        ├── summary.json
        ├── fts.json
        └── brain/
```

---

## Solución de problemas frecuentes

- **`pull` aborta indicando que Antigravity está en ejecución:**
  Cierra todas las ventanas de Antigravity IDE / App 2.0 y sesiones de `agy` CLI (si quedó algún proceso `language_server` activo tras un cierre abrupto, termínalo antes de reintentar).
- **Una conversación importada no aparece en la barra lateral al abrir Antigravity:**
  Cierra Antigravity y ejecuta `agysync pull --only <uuid> --force-overwrite --refresh-hub-cache` para limpiar `agyhub_summaries_proto.pb` (queda respaldado en `backup_dir`) y que Antigravity regenere su caché de UI desde `conversation_summaries.db`.
- **`status` o `doctor` avisa de URIs sin raíz mapeada:**
  Agrega una nueva clave en `roots` en todas tus máquinas (por ejemplo `agysync config set roots.<nombre> <ruta>`) con su ruta equivalente en cada SO y vuelve a ejecutar `push` / `pull`.
- **Necesitas deshacer el último `pull`:**
  Cierra Antigravity y ejecuta `agysync restore-backup latest`.
- **Conflicto si editaste la misma conversación en dos equipos antes de sincronizar:**
  Por defecto, `pull` conserva la versión con `last_modified_time` más reciente (`skip_local_newer`) para evitar pérdida de datos. Si quieres revisar la versión remota, léela directamente en `archive/` o usa `pull --force-overwrite --only <uuid>` si deseas quedarte con la del repositorio.
