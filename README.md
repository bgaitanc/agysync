# `agysync`

Herramienta CLI multiplataforma escrita en **Go** (`CGO_ENABLED=0`, binario único sin dependencias de runtime) para **respaldar y sincronizar conversaciones de Google Antigravity** entre **Linux, Windows y macOS** usando un **repositorio privado de GitHub**.

Permite dos cosas al mismo tiempo:
1. **Retomar conversaciones reales dentro de Antigravity** en otro sistema operativo (preservando bases SQLite, artefactos de `brain/`, anotaciones, proyectos y búsqueda FTS5).
2. **Mantener un archivo legible en Markdown** (`archive/`) consultable y buscable directamente desde GitHub web o cualquier editor de texto.

> [!CAUTION]
> **Privacidad:** El repositorio donde sincronices tus conversaciones (`remote_url`) debe ser **SIEMPRE PRIVADO**. Los transcripts y archivos de `brain/` pueden contener fragmentos de código, rutas locales y contexto de trabajo sensible.

---

## Por qué usar `agysync` en lugar de sincronizar carpetas directamente

Sincronizar `~/.gemini/antigravity` directamente con Dropbox, OneDrive, Syncthing o Git sin procesamiento causa dos problemas graves:
1. **Corrupción o pérdida silenciosa en SQLite (`WAL`):** tanto `conversations/<uuid>.db` como el índice global `conversation_summaries.db` usan SQLite en modo WAL (`-wal`/`-shm`). Sobreescribir `conversation_summaries.db` entre equipos oculta las conversaciones previas de la otra máquina.
2. **Rutas absolutas incompatibles entre SOs:** `file:///home/brian/Source/...` en Linux no coincide con `file:///C:/Users/brian/Source/...` en Windows ni dentro de JSON/SQLite ni dentro de los blobs binarios protobuf (`raw_summary` y `trajectory_metadata_blob`).

`agysync` resuelve esto por diseño:
- **Snapshots consistentes sin tocar tus archivos vivos:** usa `VACUUM INTO` y verificación `PRAGMA integrity_check` en `push`.
- **Merge estrictamente aditivo:** jamás sobreescribe `conversation_summaries.db` completo; hace `UPSERT` por `conversation_id` comparando `last_modified_time` y actualiza `conversations_fts` solo para los hilos importados.
- **Traducción portable de rutas y protobufs:** normaliza rutas mediante `roots` configurables por máquina (`agysync://root/...`) y reescribe el wire-format protobuf (`protowire`) validando integridad.
- **Deduplicación inteligente de proyectos:** si un mismo repositorio ya existe en Linux y Windows con distinto `project_id`, reutiliza el ID local para evitar proyectos duplicados.
- **Guardias de seguridad:** bloquea `pull` si Antigravity está corriendo (`daemon/*.json`) y crea un **respaldo automático `pre-sync`** antes de modificar archivos locales.
- **Sin Git LFS:** guarda los snapshots SQLite sin pre-comprimir para que Git aplique compresión zlib (~70%) y deltas binarios sin agotar la cuota mensual de 1 GB de bandwidth de GitHub Free LFS.

---

## Qué sincroniza vs qué excluye

| Elemento | ¿Se sincroniza? | Notas |
| :--- | :---: | :--- |
| `conversations/<uuid>.db` | **Sí** | Snapshot limpio sin `-wal`/`-shm`, `trajectory_metadata_blob` traducido |
| `annotations/<uuid>.pbtxt` | **Sí** | Títulos, pineados, timestamps de vista |
| `conversation_summaries.db` + `conversations_fts` | **Sí (merge aditivo)** | Exportado por UUID en `summary.json` + `fts.json`; fusionado sin borrar chats locales |
| `~/.gemini/config/projects/*.json` | **Sí (deduplicado)** | `folderUri` normalizado; omite allowlists `permissionGrants` específicos de máquina |
| `~/.gemini/GEMINI.md` y `AGENTS.md` | **Sí (aditivo)** | Reglas globales portables; nunca sobreescribe versiones locales más recientes |
| `~/.gemini/config/skills/` y `skills.json` | **Sí (aditivo)** | Skills globales; preserva skills propios de cada equipo y excluye `node_modules`/`.git` |
| Lista de plugins instalados (`plugins-installed.json`) | **Sí (solo lectura)** | Inventario informativo por máquina (no copia archivos binarios ni modifica `plugins/`) |
| `~/.gemini/config/mcp_config.json` | **Opcional (`false` por defecto)** | Desactivado por defecto porque suele incluir rutas/tokens del SO; activable con `include_mcp_config: true` |
| `brain/<uuid>/` (artefactos, `scratch/`, `.user_uploaded/`, `.system_generated/logs/`) | **Sí** | Excluye `browser_sandbox/`, `*.lock`, archivos `> max_file_size_mb` (40 MB) y `.system_generated/steps/` por defecto |
| Archivo legible `archive/<proyecto>/<fecha>-<titulo>-<uuid8>.md` | **Sí** | Generado automáticamente desde `transcript_full.jsonl` |
| `config.json`, `plugins/` (binarios), `installation_id`, `antigravity_state.pbtxt`, `daemon/`, `presence/`, `cache/`, `crashes/`, `log/`, `persistent_terminals/` | **No** | Estado efímero o específico de cada máquina |
| `agyhub_summaries_proto.pb` | **No** | Caché local de UI (respaldado en `pre-sync`; limpiable bajo demanda con `--refresh-hub-cache`) |

---

## Requisitos previos

- **En cada equipo donde ejecutes `agysync` (Linux, Windows o macOS):** tener [`git`](https://git-scm.com/) instalado y autenticado contra tu cuenta de GitHub (SSH o credential helper HTTPS). No necesitas instalar Go ni SQLite en los equipos destino.
- **Para compilar desde el código fuente:** Go 1.26+.

---

## Instalación y compilación

### Opción 1: Instalar directo con Go (`go install`)

```bash
go install github.com/bgaitanc/agysync/cmd/agysync@latest
```

### Opción 2: Compilar localmente (desde Linux hacia todos los SOs)

```bash
# Compilar solo para este equipo -> ./bin/agysync
make build

# Instalar en tu PATH (por ejemplo ~/bin o /usr/local/bin)
cp bin/agysync ~/bin/agysync

# Cross-compilar binarios para Linux, Windows (.exe) y macOS -> ./dist/
make build-all
```

Esto genera en `dist/`:
- `agysync-linux-amd64`
- `agysync-windows-amd64.exe` (copia este archivo a tu Windows, ej. `C:\Tools\agysync.exe`, y agrégalo al `PATH`)
- `agysync-darwin-arm64` (Apple Silicon)
- `agysync-darwin-amd64` (Intel macOS)

### Opción 3: GitHub Actions / Releases

El workflow [`.github/workflows/build.yml`](.github/workflows/build.yml) ejecuta tests en Ubuntu y Windows en cada `push`/`pull_request`, y al crear un tag `v*` publica automáticamente los binarios precompilados y `SHA256SUMS.txt` en GitHub Releases.

---

## Configuración (`config.yaml`)

`agysync` guarda su configuración localmente (fuera del repositorio sincronizado):
- **Linux:** `~/.config/agysync/config.yaml` (respeta `$XDG_CONFIG_HOME`)
- **Windows:** `%APPDATA%\agysync\config.yaml`
- **macOS:** `~/Library/Application Support/agysync/config.yaml`

*(También puedes sobreescribir la ruta con la variable de entorno `AGYSYNC_CONFIG` o el flag `--config <ruta>`.)*

### Ejemplo en Gentoo / Linux

```yaml
machine_name: gentoo-desktop
gemini_dir: /home/brian/.gemini
antigravity_dir: /home/brian/.gemini/antigravity
config_dir: /home/brian/.gemini/config
repo_path: /home/brian/.local/share/agysync/data
remote_url: git@github.com:bgaitanc/antigravity-sync-data.git
branch: main
backup_dir: /home/brian/.gemini/antigravity-pre-sync-backups
roots:
  source: /home/brian/Source
  linux_stuff: /home/brian/Linux Stuff
  home: /home/brian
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
gemini_dir: C:\Users\brian\.gemini
antigravity_dir: C:\Users\brian\.gemini\antigravity
config_dir: C:\Users\brian\.gemini\config
repo_path: C:\Users\brian\AppData\Local\agysync\data
remote_url: git@github.com:bgaitanc/antigravity-sync-data.git
branch: main
backup_dir: C:\Users\brian\.gemini\antigravity-pre-sync-backups
roots:
  source: C:\Users\brian\Source
  linux_stuff: C:\Users\brian\Linux Stuff
  home: C:\Users\brian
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
> **La regla de oro de `roots`:** los **nombres de las claves** (`source`, `linux_stuff`, `home`, etc.) deben coincidir entre todas tus máquinas; los **valores** cambian según la ubicación en cada SO. `agysync` aplica coincidencia por prefijo más largo (*longest-prefix match*), por lo que `source` siempre tiene prioridad sobre `home`.

---

## Protocolo recomendado para la primera sincronización (Gentoo ↔ Windows)

Si ya tienes conversaciones en **Gentoo** y también otras conversaciones previas en **Windows**, sigue exactamente este orden para lograr riesgo prácticamente nulo:

### 1. Crea un repositorio privado vacío en GitHub
Por ejemplo `antigravity-sync-data` (sin README ni licencia inicial, o con rama `main`).

### 2. Configura y sube primero desde Gentoo
```bash
agysync init
agysync doctor
agysync push
```
Verifica en GitHub web que se crearon `conversations/`, `projects/` y los archivos legibles en `archive/`. (Este paso es de **solo lectura** sobre tu `~/.gemini/` en Gentoo.)

### 3. Configura y respalda Windows **ANTES** de hacer `pull`
En Windows:
1. **Cierra Antigravity por completo** (IDE, App 2.0 y CLI).
2. Ejecuta `agysync.exe init` y configura tus `roots` equivalentes (`source=C:\Users\brian\Source`, etc.).
3. Ejecuta `agysync.exe doctor`.
4. Ejecuta **`agysync.exe push` PRIMERO**:
   ```powershell
   agysync.exe push
   ```
   Esto sube tus conversaciones existentes de Windows al repositorio privado antes de escribir un solo byte en Windows.

### 4. Prueba controlada en Windows
1. Simula primero sin modificar nada:
   ```powershell
   agysync.exe pull --dry-run
   ```
   Revisa que tus chats de Windows aparezcan como omitidos (`skip_local_newer` / `skip_unchanged`), los proyectos compartidos como deduplicados y los chats de Gentoo como `import`.
2. Importa **una sola conversación de prueba** (usa los primeros 8 caracteres del UUID):
   ```powershell
   agysync.exe pull --only 96068d70
   ```
   (`agysync` creará automáticamente un respaldo `pre-sync` antes de escribir.)
3. Abre Antigravity en Windows y comprueba que:
   - Todos tus chats originales de Windows siguen intactos.
   - El chat importado de Gentoo aparece y se puede retomar. *(Si el chat no apareciera en la barra lateral por caché antiguo, cierra Antigravity y ejecuta `agysync.exe pull --only 96068d70 --force-overwrite --refresh-hub-cache`.)*

### 5. Sincronización completa
Cierra Antigravity en Windows y ejecuta:
```powershell
agysync.exe pull
```
Luego en Gentoo (con Antigravity cerrado) ejecuta:
```bash
agysync pull
```
A partir de este momento, ambos equipos tienen todas las conversaciones.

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
  Flags: `--remote <url>`, `--machine <nombre>`, `--repo-path <ruta>`, `--branch <rama>`, `--non-interactive`, `--force`.

- **`agysync status`**
  Muestra en solo lectura si Antigravity está abierto, cuántas conversaciones hay solo en local, solo en repo o más recientes, y si hay URIs sin raíz mapeada.

- **`agysync push`**
  Toma snapshots consistentes (`VACUUM INTO`), traduce rutas/protobufs, actualiza `archive/*.md`, exporta proyectos y hace `git commit` + `git push`. Omite automáticamente conversaciones sin cambios.
  Flags:
  - `--only <uuid>`: procesa solo una conversación (acepta UUID completo o prefijo único).
  - `--dry-run`: simula sin escribir en el repo ni hacer push.
  - `--no-git-push`: hace commit local en `repo_path` sin ejecutar `git push`.
  - `--include-thinking`: incluye bloques `<details>` con `thinking` en los `.md`.
  - `--force`: re-exporta aunque no haya cambios de timestamp/pasos.
  - `--message "..."`: mensaje de commit personalizado.

- **`agysync pull`**
  Importa de forma aditiva conversaciones nuevas o más recientes. **Falla inmediatamente si Antigravity está en ejecución.** Crea un backup `pre-sync` automático antes de escribir.
  Flags:
  - `--only <uuid>`: importa solo una conversación.
  - `--dry-run`: muestra exactamente qué se importaría/deduplicaría sin tocar `~/.gemini/`.
  - `--no-backup`: omite la creación del backup automático `pre-sync`.
  - `--force-overwrite`: reemplaza aunque la versión local tenga un `last_modified_time` más reciente.
  - `--refresh-hub-cache`: elimina `agyhub_summaries_proto.pb` (previamente respaldado) para que Antigravity lo regenere desde `conversation_summaries.db`.

- **`agysync export-md`**
  Exporta conversaciones locales a archivos Markdown sin necesidad de repo ni Git.
  Flags: `--out <dir>` (default `./agysync-markdown-export`), `--only <uuid>`, `--include-thinking`.

- **`agysync restore-backup [list | <timestamp> | latest]`**
  Lista los backups automáticos `pre-sync` o revierte `~/.gemini/antigravity` y `projects/` al estado exacto anterior a un `pull` (incluyendo la eliminación de archivos creados durante ese `pull`, salvo que pases `--keep-created`).

- **`agysync doctor`**
  Verifica instalación de `git`, sintaxis de `config.yaml`, estado del daemon de Antigravity, integridad (`PRAGMA integrity_check`) de `conversation_summaries.db` y de cada `conversations/*.db`, cobertura de `roots` y conexión al remoto de GitHub.

- **`agysync version`**
  Imprime la versión y arquitectura del binario.

*(Todos los subcomandos aceptan `--config <ruta>` antes o después del subcomando.)*

---

## Estructura del repositorio de datos en GitHub

```text
antigravity-sync-data/
├── .gitattributes
├── manifest.json
├── archive/
│   └── <proyecto>/
│       └── 2026-12-08-titulo-96068d70.md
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

- **`pull` aborta diciendo "Antigravity está en ejecución":**
  Cierra todas las ventanas de Antigravity IDE / App 2.0 y sesiones de `agy` CLI (si quedó algún proceso `language_server` colgado tras un cierre abrupto, termínalo antes de reintentar).
- **Una conversación importada no aparece en la barra lateral tras abrir Antigravity:**
  Cierra Antigravity y ejecuta `agysync pull --only <uuid> --force-overwrite --refresh-hub-cache` para limpiar `agyhub_summaries_proto.pb` (queda respaldado en `backup_dir`) y que Antigravity regenere el caché de UI desde `conversation_summaries.db`.
- **`status` o `doctor` avisa de URIs sin raíz mapeada:**
  Agrega una nueva clave en `roots` dentro de `config.yaml` en todas tus máquinas con su ruta equivalente en cada SO y vuelve a correr `push` / `pull`.
- **Quiero deshacer el último `pull`:**
  Cierra Antigravity y ejecuta `agysync restore-backup latest`.
- **Conflicto si editaste la misma conversación en dos equipos sin sincronizar antes:**
  Por defecto `pull` conserva la versión con `last_modified_time` más reciente (`skip_local_newer`) para evitar pérdida de datos. Si quieres inspeccionar la versión remota, léela directamente en `archive/` o usa `pull --force-overwrite --only <uuid>` si deseas adoptar la del repositorio.
