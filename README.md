# `agysync`

**Language:** English | [Español](README.es.md)

A cross-platform CLI tool written in **Go** (`CGO_ENABLED=0`, single static binary with zero runtime dependencies) to **back up and sync Google Antigravity conversations** across **Linux, Windows, and macOS** using a **private GitHub repository**.

It gives you two things at once:
1. **Pick up conversations right inside Antigravity** on another machine or operating system (preserving SQLite databases, `brain/` artifacts, annotations, project entries, and FTS5 search).
2. **Keep a readable Markdown archive** (`archive/`) that you can browse and search directly on GitHub or in any text editor.

> [!CAUTION]
> **Privacy:** The repository you sync your conversations to (`remote_url`) should **ALWAYS BE PRIVATE**. Transcripts and `brain/` artifacts often contain code snippets, local file paths, and sensitive work context.

---

## Why use `agysync` instead of syncing folders directly

Syncing `~/.gemini/antigravity` directly with Dropbox, OneDrive, Syncthing, or plain Git causes two serious problems:
1. **SQLite (`WAL`) corruption or silent data loss:** Both `conversations/<uuid>.db` and the global `conversation_summaries.db` index use SQLite in WAL mode (`-wal`/`-shm`). Overwriting `conversation_summaries.db` from another machine hides any conversations created locally on that device.
2. **Incompatible absolute paths across operating systems:** A Linux URI like `file:///home/user/projects/...` does not match `file:///C:/Users/user/Projects/...` on Windows—not only inside JSON and SQLite, but also inside binary protobuf blobs (`raw_summary` and `trajectory_metadata_blob`).

`agysync` solves both by design:
- **Consistent snapshots without touching live files:** Uses `VACUUM INTO` followed by `PRAGMA integrity_check` during `push`.
- **Strictly additive merging:** Never overwrites `conversation_summaries.db` as a whole file; instead, it performs an `UPSERT` by `conversation_id` based on `last_modified_time` and refreshes `conversations_fts` only for imported threads.
- **Portable path and protobuf rewriting:** Normalizes paths using configurable per-machine `roots` (`agysync://root/...`) and rewrites protobuf wire-format fields (`protowire`) with post-write validation.
- **Smart project deduplication:** When the same repository lives on Linux and Windows under different `project_id` values, `agysync` reuses the existing local ID so projects never show up twice.
- **Built-in safety guards:** Blocks `pull` whenever Antigravity is running (`daemon/*.json`) and creates an automatic **`pre-sync` backup** before modifying local files.
- **No Git LFS required:** Stores SQLite snapshots uncompressed so Git handles zlib compression (~70%) and binary deltas natively without burning through GitHub Free's 1 GB monthly LFS bandwidth cap.

---

## What gets synced vs. what stays local

| Item | Synced? | Notes |
| :--- | :---: | :--- |
| `conversations/<uuid>.db` | **Yes** | Clean snapshot without `-wal`/`-shm`, with translated `trajectory_metadata_blob` |
| `annotations/<uuid>.pbtxt` | **Yes** | Titles, pinned state, and view timestamps |
| `conversation_summaries.db` + `conversations_fts` | **Yes (additive merge)** | Exported per UUID into `summary.json` + `fts.json`; merged without deleting local chats |
| `~/.gemini/config/projects/*.json` | **Yes (deduplicated)** | Normalized `folderUri` entries; omits machine-specific `permissionGrants` allowlists |
| `~/.gemini/GEMINI.md` and `AGENTS.md` | **Yes (additive)** | Portable global rules; never overwrites newer local edits |
| `~/.gemini/config/skills/` and `skills.json` | **Yes (additive)** | Global skills; preserves machine-local skills and skips `node_modules`/`.git` |
| Installed plugins inventory (`plugins-installed.json`) | **Yes (read-only)** | Per-machine inventory for reference (does not copy binaries or modify `plugins/`) |
| `~/.gemini/config/mcp_config.json` | **Optional (`false` by default)** | Disabled by default since it often contains OS paths or tokens; enable with `include_mcp_config: true` |
| `brain/<uuid>/` (artifacts, `scratch/`, `.user_uploaded/`, `.system_generated/logs/`) | **Yes** | Excludes `browser_sandbox/`, `*.lock`, files over `max_file_size_mb` (40 MB), and `.system_generated/steps/` by default |
| Readable archive `archive/<project>/<date>-<title>-<uuid8>.md` | **Yes** | Generated automatically from `transcript_full.jsonl` |
| `config.json`, `plugins/` (binaries), `installation_id`, `antigravity_state.pbtxt`, `daemon/`, `presence/`, `cache/`, `crashes/`, `log/`, `persistent_terminals/` | **No** | Ephemeral or machine-specific runtime state |
| `agyhub_summaries_proto.pb` | **No** | Local UI cache (backed up in `pre-sync`; clear on demand with `--refresh-hub-cache`) |

---

## Prerequisites

- **On every machine where you run `agysync` (Linux, Windows, or macOS):** Have [`git`](https://git-scm.com/) installed and authenticated with your GitHub account (via SSH or an HTTPS credential helper). You do not need Go or SQLite installed on target machines.
- **To build from source:** Go 1.26 or newer.

---

## Installation and building

### Option 1: Install directly with Go (`go install`)

```bash
go install github.com/bgaitanc/agysync/cmd/agysync@latest
```

### Option 2: Build from source (including cross-compiling for all OSes)

```bash
# Build for your current machine -> ./bin/agysync
make build

# Build and install directly into GOBIN (or $(go env GOPATH)/bin)
make install

# Or copy the local binary manually into your PATH (for example ~/bin or /usr/local/bin)
cp bin/agysync ~/bin/agysync

# Cross-compile binaries for Linux, Windows (.exe), and macOS -> ./dist/
make build-all
```

This generates the following binaries inside `dist/`:
- `agysync-linux-amd64`
- `agysync-windows-amd64.exe` (copy to a folder on Windows, e.g. `C:\Tools\agysync.exe`, and add it to `PATH`)
- `agysync-darwin-arm64` (Apple Silicon)
- `agysync-darwin-amd64` (Intel macOS)

### Option 3: GitHub Actions / Releases

The workflow [`.github/workflows/build.yml`](.github/workflows/build.yml) runs tests on Ubuntu and Windows for every `push` and `pull_request`, and publishes prebuilt binaries plus `SHA256SUMS.txt` to GitHub Releases whenever a `v*` tag is pushed.

### Manual page (Linux / macOS)

```bash
# Install English and Spanish agysync(1) man pages from source (override PREFIX for user-local install)
make install-man
make install-man PREFIX=~/.local

# Read the installed man page
man agysync
man -L es agysync

# Read the embedded man page directly from the binary (auto-formatted on TTY, including Windows)
agysync man
agysync man -l es

# Print raw roff source (pipes, redirects, or --raw)
agysync man --raw > agysync.1
```

---

## Configuration (`config.yaml`)

`agysync` stores its settings locally on each machine (outside the synced data repository):
- **Linux:** `~/.config/agysync/config.yaml` (respects `$XDG_CONFIG_HOME`)
- **Windows:** `%APPDATA%\agysync\config.yaml`
- **macOS:** `~/Library/Application Support/agysync/config.yaml`

*(You can also override the config file location with the `AGYSYNC_CONFIG` environment variable or `-c, --config <path>`. To set the CLI language or color mode for a single run without changing `config.yaml`, use `-l, --lang <en|es|auto>` / `AGYSYNC_LANG` or `--color <auto|always|never>` / `AGYSYNC_COLOR` (`NO_COLOR` also disables `auto`); to persist changes in `config.yaml`, use `agysync config set language <en|es|auto>`, `agysync config set color <auto|always|never>`, or `agysync init`.)*

### Example on Linux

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

### Equivalent example on Windows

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
> **The golden rule of `roots`:** Key **names** (`projects`, `work`, `home`, etc.) must match across all your machines, while their **values** point to the actual path on each OS. `agysync` uses longest-prefix matching, so `projects` always takes priority over `home`.

---

## Recommended first-time sync walkthrough (Linux ↔ Windows / macOS)

If you already have existing conversations on **Machine A (e.g. Linux)** and **Machine B (e.g. Windows)**, follow these steps in order for a virtually risk-free setup:

### 1. Create an empty private repository on GitHub
For example, `antigravity-sync-data` (leave it empty without an initial README or license, or initialize a `main` branch).

### 2. Set up and push first from Machine A (Linux)
```bash
agysync init
agysync doctor
agysync push
```
Check GitHub in your browser to confirm `conversations/`, `projects/`, and the readable files in `archive/` appeared. *(This step is strictly **read-only** on your local `~/.gemini/` directory.)*

### 3. Set up and back up Machine B (Windows) **BEFORE** pulling
On Windows:
1. **Close Antigravity completely** (IDE, App 2.0, and CLI).
2. Run `agysync.exe init` and configure matching `roots` (`projects=C:\Users\user\Projects`, etc.).
3. Run `agysync.exe doctor`.
4. Run **`agysync.exe push` FIRST**:
   ```powershell
   agysync.exe push
   ```
   This safely uploads your existing Windows conversations to the private repository before a single byte is written locally.

### 4. Run a controlled test on Machine B
1. Preview the pull first without changing anything:
   ```powershell
   agysync.exe pull --pretend
   ```
   Confirm that your local Windows chats show up as skipped (`skip_local_newer` / `skip_unchanged`), shared projects show up as deduplicated, and Machine A's chats show up as `import`.
2. Import **just one test conversation** (using the first 8 characters of its UUID):
   ```powershell
   agysync.exe pull --only a1b2c3d4
   ```
   *(`agysync` automatically creates a `pre-sync` backup before writing.)*
3. Open Antigravity on Windows and verify that:
   - All of your original Windows chats are still intact.
   - The imported chat from Machine A appears and can be resumed. *(If a chat does not show up in the sidebar due to a stale UI cache, close Antigravity and run `agysync.exe pull --only a1b2c3d4 --force-overwrite --refresh-hub-cache`.)*

### 5. Complete the full sync
Close Antigravity on Windows and run:
```powershell
agysync.exe pull
```
Then on Linux (with Antigravity closed), run:
```bash
agysync pull
```
From this point forward, both machines have your complete conversation history.

---

## Daily usage and command reference

```bash
# Typical workflow when switching machines:
# 1. When finishing on Machine A:
agysync push

# 2. When starting on Machine B (with Antigravity closed):
agysync pull
```

### Available commands

- **`agysync init`**
  Creates `config.yaml` by auto-detecting default paths and suggesting `roots` from `projects/*.json`.
  Flags: `-r, --remote <url>`, `-m, --machine <name>`, `-p, --repo-path <path>`, `-b, --branch <branch>`, `-a, --antigravity-dir <path>`, `-d, --config-dir <path>`, `-y, --non-interactive`, `-f, --force`.

- **`agysync config <list | get | set | unset>`**
  Inspects or updates settings in an existing `config.yaml` using dot-notation keys (`machine_name`, `tags`, `language`, `roots.<name>`, `sync.include_mcp_config`, etc.):
  - `list`: print all effective settings in `key=value` format.
  - `get <key>`: print the current value of `<key>`.
  - `set <key> <value>` (or `set <key>=<value>`): validate and save a new value (`unset` removes `roots.<name>`, clears `remote_url` / `tags`, or resets other keys to their defaults; changing `remote_url` only updates `config.yaml` and warns if an existing Git `origin` differs).
  ```bash
  agysync config list
  agysync config set tags personal,desktop
  agysync config set language es
  agysync config set sync.include_mcp_config true
  agysync config set roots.work /home/user/work
  agysync config unset roots.work
  ```

- **`agysync ignore <init | path | show | check | edit>`**
  Manages shared (`<repo_path>/.agysyncignore`) and optional local (`<config_dir>/.agysyncignore`) environment-scoping and ignore rules:
  - `init`: create a commented `.agysyncignore` template (`-L, --local`, `-f, --force`).
  - `path`: print the resolved path as raw `stdout` (`-L, --local`).
  - `show`: print the active environment (`os`, `families`, `machine`, `tags`) and numbered rules (`-L, --local`).
  - `check`: evaluate rules against local and repo items with `file:line` explanations and inheritance (`-s, --os <os>`, `-m, --machine <name>`, `-t, --tag <tag>`, `-a, --all`).
  - `edit`: open `.agysyncignore` in `$VISUAL` / `$EDITOR` and validate syntax on exit (`-L, --local`).

- **`agysync status`**
  Shows (read-only) whether Antigravity is running, how many conversations are local-only, repo-only, or newer on either side, `.agysyncignore` filtered/stale counts, and whether any URIs lack a mapped root.
  Flags: `-I, --no-ignore`.

- **`agysync push`**
  Takes consistent snapshots (`VACUUM INTO`), translates paths and protobufs, updates `archive/*.md`, exports projects, and runs `git commit` + `git push`. Automatically skips unchanged conversations and items filtered by `.agysyncignore`.
  Flags:
  - `-o, --only <uuid>`: process only one conversation (accepts full UUID or unique prefix).
  - `-p, --pretend`: preview what would be exported without writing anything.
  - `-P, --prune`: remove locally deleted conversations, archived `.md` files, projects, skills, global rules, and opt-in `mcp_config.json` from the sync repository and record tombstones in `deletions.json` (protects items excluded by `.agysyncignore`; previewable with `--pretend`; incompatible with `--only`).
  - `--prune-ignored`: remove old repository snapshots of `[ignore]` items without touching local files or creating tombstones (never removes `[only]`/`[exclude]` items; previewable with `--pretend`; incompatible with `--only`).
  - `-I, --no-ignore`: bypass `.agysyncignore` rules for this run.
  - `-G, --no-git-push`: create a local commit in `repo_path` without running `git push`.
  - `-t, --include-thinking`: include `<details>` reasoning blocks in exported `.md` files.
  - `-f, --force`: re-export even when timestamps and step counts have not changed.
  - `-m, --message "..."`: custom Git commit message.

- **`agysync pull`**
  Additively imports new or newer conversations (including title/annotation renames and existing project name updates while preserving local permissions and paths). **Fails immediately if Antigravity is running.** Creates an automatic `pre-sync` backup before writing.
  Flags:
  - `-o, --only <uuid>`: import only one conversation.
  - `-p, --pretend`: show exactly what would be imported, renamed, deduplicated, filtered, or pruned without touching `~/.gemini/`.
  - `-P, --prune`: propagate deletions recorded in `deletions.json` to this machine without touching unpushed local items, newer local edits, or out-of-scope copies, with full `pre-sync` backup recovery via `restore-backup` (incompatible with `--only`).
  - `--prune-ignored`: remove local copies of out-of-scope (`[only:...]` / `[exclude:...]`) items after creating a `pre-sync` backup (never removes `[ignore]` items; incompatible with `--only`).
  - `-I, --no-ignore`: bypass `.agysyncignore` rules for this run.
  - `-B, --no-backup`: skip creating the automatic `pre-sync` backup.
  - `-f, --force-overwrite`: overwrite even if the local version has a newer `last_modified_time`.
  - `-r, --refresh-hub-cache`: remove `agyhub_summaries_proto.pb` (backed up first) so Antigravity rebuilds its UI cache from `conversation_summaries.db`.

- **`agysync merge-projects [options] <source> <target>`**
  Lists local projects with conversation counts and duplicate-folder markers, or safely merges a duplicate project into a target project (rewriting SQLite metadata, `raw_summary`, and FTS5 project names with an automatic `pre-sync` backup, clearing `agyhub_summaries_proto.pb`, and recording a merge tombstone in `repo_path`). **Fails immediately if Antigravity is running** unless `--list` or `--pretend` is used.
  Flags:
  - `-L, --list`: list local projects, conversation counts, and `[DUP]` markers (read-only).
  - `-n, --name <name>`: rename the target project while merging.
  - `-p, --pretend`: simulate the merge without modifying local files or `repo_path`.
  - `-B, --no-backup`: skip creating the automatic `pre-sync` backup.
  - `-R, --no-repo-cleanup`: do not remove the source project or record a merge tombstone in `repo_path`.

- **`agysync export-md`**
  Exports local conversations to Markdown files without needing a sync repository or Git.
  Flags: `-d, --out <dir>` (default `./agysync-markdown-export`), `-o, --only <uuid>`, `-t, --include-thinking`, `-I, --no-ignore`.

- **`agysync restore-backup [list | <timestamp> | latest]`**
  Lists automatic `pre-sync` backups or rolls `~/.gemini/antigravity` and `projects/` back to the exact state prior to a `pull` (including deleting files created during that `pull`, unless `-k, --keep-created` is passed).

- **`agysync doctor`**
  Checks `git` availability, `config.yaml` syntax, Antigravity daemon status, SQLite integrity (`PRAGMA integrity_check`) for `conversation_summaries.db` and every `conversations/*.db`, `roots` coverage, and GitHub remote connectivity.

- **`agysync ui [options]`**
  Starts the embedded local web UI (Vue 3) strictly on `127.0.0.1` using a random session token (`HttpOnly; SameSite=Strict` cookie), strict `Host`/`Origin`/CSRF checks, and live Server-Sent Events (SSE) progress with cancellation. Covers full CLI parity: Dashboard/sync (`status`, `push`, `pull` with `pretend` preview, search, and direction-scoped multi-selection), setup wizard/settings (`init`, `config`), `.agysyncignore` editor with atomic `file:line` validation and simulator (`ignore`), multi-select Markdown exporter (`export-md`), diagnostics (`doctor`), backups (`restore-backup`), project merging (`merge-projects`), and integrated Help/manual viewer (`man`).
  - `--port <port>`: Local TCP port on `127.0.0.1` (`0` = random ephemeral port, default).
  - `-n, --no-open`: Print the authenticated URL without opening the default browser automatically.

- **`agysync man [options]`**
  Displays the embedded `agysync(1)` manual page, honoring `-l, --lang` and `AGYSYNC_LANG`. On interactive terminals, it launches `man(1)` when available or falls back to the built-in roff renderer and pager (`$PAGER`, `less`, or `more` on Windows). When piped or redirected, it prints raw roff source without ANSI codes.
  - `-r, --raw`: Print the raw roff source to `stdout` without formatting or paging.

- **`agysync version`**
  Prints the binary version, OS, and architecture (also `-v, --version`).

*(All subcommands accept global flags `-c, --config <path>`, `-l, --lang <en|es|auto>`, `--color <auto|always|never>` (also `y`/`n`; auto-detects TTY and honors `NO_COLOR`), and `-h, --help` before or after the subcommand. On Windows, `/?` is also accepted as an alias for `--help`. Short flags can be bundled in POSIX style, e.g. `agysync push -pP`, `agysync pull -fPr`, or `agysync push -ftm "quick sync"`.)*

---

## Environment scoping and ignore rules (`.agysyncignore`)

Use `.agysyncignore` when a project, conversation, skill, or customization file should only sync on specific operating systems/machines—or should never be backed up at all.

Two files are supported (loaded in order; the last matching rule wins, just like `.gitignore`):
1. **Shared (versioned in Git):** `<repo_path>/.agysyncignore` — travels automatically to all machines.
2. **Local optional override:** `<config_dir>/.agysyncignore` (next to `config.yaml`, never committed to Git) — overrides shared rules or hides local items without naming them in Git.

### Getting started

```bash
# 1. Update agysync on each machine
go install github.com/bgaitanc/agysync/cmd/agysync@latest

# 2. (Optional) Assign profile tags to this machine
agysync config set tags personal,desktop

# 3. Create the commented template in the data repo (or add --local)
agysync ignore init

# 4. Edit rules with $VISUAL / $EDITOR (syntax is validated on exit)
agysync ignore edit

# 5. Preview rules and simulate other operating systems before syncing
agysync ignore check
agysync ignore check --os windows
agysync ignore check --os macos
agysync ignore check --os freebsd

# 6. Publish .agysyncignore to the repository
agysync push -p
agysync push

# 7. Sync on other machines (with Antigravity closed)
agysync pull -p
agysync pull

# 8. (Optional) Clean local copies of items restricted to another OS (backed up first)
agysync pull --prune-ignored -p
agysync pull --prune-ignored

# 9. (Optional) Remove old repo snapshots of items later added under [ignore]
agysync push --prune-ignored -p
agysync push --prune-ignored
```

### Sections and semantics

| Section | Positive rule (`pattern`) | Negated rule (`!pattern`) |
| :--- | :--- | :--- |
| `[ignore]` *(default)* | Skip `push`, `archive/`, and `pull` everywhere | Re-include everywhere |
| `[only:<expr>]` | Sync where `<expr>` matches; `out_of_scope` elsewhere | Re-include everywhere |
| `[exclude:<expr>]` | `out_of_scope` where `<expr>` matches; sync elsewhere | Re-include everywhere |

### Environment selectors and entity prefixes

| Kind | Syntax | Notes |
| :--- | :--- | :--- |
| OS (`runtime.GOOS`) | `linux`, `darwin` (`macos`), `windows` (`win`), `freebsd`, `openbsd`, `netbsd`, `dragonfly` | Also accepts `solaris`, `illumos`, `aix`, `plan9`, `android` |
| OS families | `bsd`, `unix` | `bsd` covers FreeBSD/OpenBSD/NetBSD/DragonFly; `unix` covers Linux/macOS/BSD/etc. |
| Identity / tags | `machine:<glob>`, `tag:<name>` | Matches `machine_name` and optional `tags` in `config.yaml` |
| Boolean operators | `,` (OR), `+` (AND), `!` (NOT) | Example: `[only:linux+tag:work]` or `[only:unix+!macos]` |
| Projects | `project:<name\|id\|glob>` | Conversations inherit the project rule automatically |
| Conversations | `conv:<uuid\|prefix\|glob>`, `title:<glob>` | Direct rules override inherited project rules |
| Paths | `path:<glob>` | Matches portable `agysync://root/...` URIs and local paths (`**` supported) |
| Customizations | `skill:<name\|glob>`, `file:<path\|glob>` | `file:` covers `GEMINI.md`, `AGENTS.md`, `mcp_config.json`, `skills/**` |

### Example `.agysyncignore`

```ini
# Never back up or pull anywhere
[ignore]
project:scratch-*
title:temp debug*

# Back up on Linux, protect from push --prune on Windows/macOS
[only:linux]
project:linux-tools
skill:linux-packaging

# Sync on Linux and any BSD system
[only:linux,bsd]
project:unix-scripts

# Sync everywhere except Windows, but keep one cross-OS conversation
[exclude:windows]
project:posix-dotfiles
!conv:deadbeef
```

### Existing items and safety guarantees

- **Retroactive evaluation:** Rules apply immediately to existing projects, conversations, and skills on the next `status`, `push`, `pull`, or `ignore check`.
- **Protected from `push --prune`:** Items marked `out_of_scope` or `ignore` are never pruned from Git when missing on another machine.
- **Non-destructive by default:** Changing `.agysyncignore` never deletes existing local or repo copies during plain `pull`, `pull --prune`, `push`, or `push --prune`.
- **Symmetric opt-in cleanup:** `pull --prune-ignored` removes **local** copies of `out_of_scope` items (after a `pre-sync` backup; never deletes `[ignore]`). Conversely, `push --prune-ignored` removes old **repo** snapshots of `[ignore]` items without touching local files or creating tombstones (earlier Git commits still contain previous versions).

---

## Data repository layout on GitHub

```text
antigravity-sync-data/
├── .gitattributes
├── .agysyncignore
├── manifest.json
├── deletions.json
├── archive/
│   └── <project>/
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

## Troubleshooting

- **`pull` aborts saying Antigravity is running:**
  Close all Antigravity IDE / App 2.0 windows and `agy` CLI sessions (if a stale `language_server` process stayed alive after an abrupt exit, terminate it before retrying).
- **An imported conversation is missing from the sidebar after opening Antigravity:**
  Close Antigravity and run `agysync pull --only <uuid> --force-overwrite --refresh-hub-cache` to clear `agyhub_summaries_proto.pb` (it stays backed up in `backup_dir`) so Antigravity regenerates its UI cache from `conversation_summaries.db`.
- **`status` or `doctor` warns about unmapped URIs:**
  Add a new key under `roots` on all of your machines (for example `agysync config set roots.<name> <path>`) with each OS's equivalent path, then run `push` / `pull` again.
- **Need to undo the last `pull`:**
  Close Antigravity and run `agysync restore-backup latest`.
- **Same conversation edited on two machines before syncing:**
  By default, `pull` keeps the version with the newer `last_modified_time` (`skip_local_newer`) to prevent data loss. To inspect the remote version, read it directly under `archive/`, or run `pull --force-overwrite --only <uuid>` if you want to adopt the repository copy.
