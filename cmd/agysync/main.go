package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/gitrepo"
	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/syncer"
)

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, in io.Reader, out, errOut io.Writer) int {
	cfgPathOverride, rest, err := extractConfigFlag(args)
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 2
	}
	if len(rest) == 0 {
		printUsage(out)
		return 0
	}

	sub := rest[0]
	subArgs := rest[1:]

	switch sub {
	case "-h", "--help", "help":
		printUsage(out)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintf(out, "agysync %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return 0
	case "init":
		return cmdInit(cfgPathOverride, subArgs, in, out, errOut)
	case "status":
		return cmdStatus(cfgPathOverride, subArgs, out, errOut)
	case "push":
		return cmdPush(cfgPathOverride, subArgs, out, errOut)
	case "pull":
		return cmdPull(cfgPathOverride, subArgs, out, errOut)
	case "export-md":
		return cmdExportMD(cfgPathOverride, subArgs, out, errOut)
	case "restore-backup":
		return cmdRestoreBackup(cfgPathOverride, subArgs, out, errOut)
	case "doctor":
		return cmdDoctor(cfgPathOverride, subArgs, out, errOut)
	default:
		fmt.Fprintf(errOut, "Subcomando desconocido: %q\n\n", sub)
		printUsage(errOut)
		return 2
	}
}

func printUsage(w io.Writer) {
	fmt.Fprint(w, `agysync — Respaldo y sincronización multi-SO de conversaciones de Antigravity

Uso:
  agysync [--config <ruta>] <comando> [opciones]

Comandos:
  init            Crea config.yaml local detectando rutas de Antigravity y proyectos
  status          Muestra estado local vs repositorio (solo lectura)
  push            Exporta conversaciones, genera Markdown y sube cambios a GitHub
  pull            Importa conversaciones de forma aditiva (requiere Antigravity cerrado)
  export-md       Exporta conversaciones locales a archivos Markdown legibles
  restore-backup  Lista o restaura un respaldo automático pre-sync
  doctor          Verifica dependencias, integridad SQLite, rutas y acceso remoto
  version         Muestra la versión instalada

Usa "agysync <comando> --help" para ver las opciones de cada comando.
`)
}

func extractConfigFlag(args []string) (string, []string, error) {
	var cfgPath string
	var out []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			out = append(out, args[i:]...)
			break
		}
		if a == "--config" || a == "-config" {
			if i+1 >= len(args) {
				return "", nil, errors.New("--config requiere una ruta")
			}
			cfgPath = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(a, "--config=") {
			cfgPath = strings.TrimPrefix(a, "--config=")
			continue
		}
		if strings.HasPrefix(a, "-config=") {
			cfgPath = strings.TrimPrefix(a, "-config=")
			continue
		}
		out = append(out, a)
	}
	return cfgPath, out, nil
}

func resolveAndLoadConfig(cfgOverride string) (*config.Config, string, error) {
	p := cfgOverride
	if p == "" {
		var err error
		p, err = config.DefaultConfigPath()
		if err != nil {
			return nil, "", err
		}
	}
	cfg, err := config.Load(p)
	if err != nil {
		return nil, p, fmt.Errorf("%w\nEjecuta primero 'agysync init' para crear la configuración local", err)
	}
	return cfg, p, nil
}

func cmdInit(cfgOverride string, args []string, in io.Reader, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(errOut)
	remote := fs.String("remote", "", "URL del repositorio privado de GitHub")
	machine := fs.String("machine", "", "Nombre identificador de este equipo")
	repoPath := fs.String("repo-path", "", "Ruta local donde clonar el repositorio de datos")
	branch := fs.String("branch", "", "Rama Git a usar (por defecto main)")
	agyDir := fs.String("antigravity-dir", "", "Ruta a ~/.gemini/antigravity")
	cfgDir := fs.String("config-dir", "", "Ruta a ~/.gemini/config")
	nonInteractive := fs.Bool("non-interactive", false, "No preguntar por consola")
	force := fs.Bool("force", false, "Sobreescribir config.yaml si ya existe")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfgPath := cfgOverride
	if cfgPath == "" {
		var err error
		cfgPath, err = config.DefaultConfigPath()
		if err != nil {
			fmt.Fprintf(errOut, "Error: %v\n", err)
			return 1
		}
	}

	if _, err := os.Stat(cfgPath); err == nil && !*force {
		if *nonInteractive {
			fmt.Fprintf(errOut, "El archivo %s ya existe. Usa --force para sobreescribir.\n", cfgPath)
			return 1
		}
	}

	cfg, err := config.DefaultConfig()
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}
	if *agyDir != "" {
		cfg.AntigravityDir = *agyDir
	}
	if *cfgDir != "" {
		cfg.ConfigDir = *cfgDir
	}
	if suggested, err := config.SuggestRoots(cfg.ConfigDir, ""); err == nil && len(suggested) > 0 {
		cfg.Roots = suggested
	}
	if *machine != "" {
		cfg.MachineName = *machine
	}
	if *remote != "" {
		cfg.RemoteURL = *remote
	}
	if *repoPath != "" {
		cfg.RepoPath = *repoPath
	}
	if *branch != "" {
		cfg.Branch = *branch
	}

	if !*nonInteractive {
		reader := bufio.NewReader(in)
		if _, err := os.Stat(cfgPath); err == nil && !*force {
			ans := promptLine(reader, out, fmt.Sprintf("Ya existe %s. ¿Sobreescribir? (s/N)", cfgPath), "n")
			if !isAffirmative(ans) {
				fmt.Fprintln(out, "Operación cancelada.")
				return 0
			}
		}
		cfg.MachineName = promptLine(reader, out, fmt.Sprintf("Nombre de este equipo [%s]", cfg.MachineName), cfg.MachineName)
		cfg.RemoteURL = promptLine(reader, out, fmt.Sprintf("URL del repo privado en GitHub [%s]", cfg.RemoteURL), cfg.RemoteURL)
		cfg.RepoPath = promptLine(reader, out, fmt.Sprintf("Carpeta local del repo de datos [%s]", cfg.RepoPath), cfg.RepoPath)

		fmt.Fprintln(out, "\nRaíces detectadas para traducir rutas entre Linux/Windows/macOS:")
		printRoots(out, cfg.Roots)
		extra := promptLine(reader, out, "Agregar o ajustar raíz (formato nombre=/ruta, Enter para continuar)", "")
		for strings.TrimSpace(extra) != "" {
			if k, v, ok := strings.Cut(extra, "="); ok {
				k = strings.TrimSpace(k)
				v = strings.TrimSpace(v)
				if k != "" && v != "" {
					cfg.Roots[k] = v
				}
			} else {
				fmt.Fprintln(out, "Formato inválido. Usa nombre=/ruta (ej. source=C:/Users/brian/Source)")
			}
			extra = promptLine(reader, out, "Otra raíz (Enter para terminar)", "")
		}
	}

	if err := config.Save(cfgPath, cfg); err != nil {
		fmt.Fprintf(errOut, "Error guardando configuración: %v\n", err)
		return 1
	}

	fmt.Fprintf(out, "\nConfiguración guardada en: %s\n", cfgPath)
	fmt.Fprintln(out, "Raíces configuradas:")
	printRoots(out, cfg.Roots)

	if cfg.RemoteURL != "" && !*nonInteractive {
		reader := bufio.NewReader(in)
		ans := promptLine(reader, out, "¿Inicializar/clonar ahora el repositorio de datos? (S/n)", "s")
		if isAffirmative(ans) {
			if err := gitrepo.EnsureRepo(cfg.RepoPath, cfg.RemoteURL, cfg.Branch); err != nil {
				fmt.Fprintf(errOut, "Aviso al preparar repo: %v\n", err)
				return 1
			}
			fmt.Fprintf(out, "Repositorio listo en: %s\n", cfg.RepoPath)
		}
	}
	return 0
}

func cmdStatus(cfgOverride string, args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(errOut)
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, cfgPath, err := resolveAndLoadConfig(cfgOverride)
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}
	eng := syncer.NewEngine(cfg)
	eng.Out = out
	eng.Err = errOut

	rep, err := eng.Status()
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}

	fmt.Fprintf(out, "Equipo: %s (%s)\n", cfg.MachineName, runtime.GOOS)
	fmt.Fprintf(out, "Config: %s\n", cfgPath)
	fmt.Fprintf(out, "Repo datos: %s (inicializado: %v)\n", cfg.RepoPath, rep.RepoExists)
	if rep.Running != nil {
		fmt.Fprintf(out, "Estado Antigravity: EN EJECUCIÓN (%s)\n", rep.Running.Reason)
	} else {
		fmt.Fprintln(out, "Estado Antigravity: cerrado")
	}
	fmt.Fprintf(out, "\nResumen: %d locales | %d en repo | %d sincronizadas\n", rep.LocalCount, rep.RepoCount, rep.SyncedCount)
	if c := rep.Customizations; c != nil {
		mcpState := "desactivado"
		if c.MCPEnabled {
			mcpState = "activado"
		}
		fmt.Fprintf(out, "Personalizaciones: %d regla(s) local(es) / %d en repo | %d skill(s) locales / %d en repo | %d plugin(s) | mcp_config=%s\n",
			len(c.LocalRules), len(c.RepoRules), len(c.LocalSkills), len(c.RepoSkills), c.PluginsCount, mcpState)
		if c.PendingPushFiles > 0 || c.PendingPullFiles > 0 {
			fmt.Fprintf(out, "  Pendientes personalizaciones: %d por subir | %d por bajar\n", c.PendingPushFiles, c.PendingPullFiles)
		}
	}

	printBriefList(out, "Solo locales (pendientes de push)", rep.OnlyLocal)
	printBriefList(out, "Solo en repo (pendientes de pull)", rep.OnlyRepo)
	printBriefList(out, "Más recientes localmente", rep.LocalNewer)
	printBriefList(out, "Más recientes en repo", rep.RepoNewer)

	if len(rep.UnmappedURIs) > 0 {
		fmt.Fprintln(out, "\n[AVISO] URIs sin raíz mapeada en config.yaml:")
		for _, u := range rep.UnmappedURIs {
			fmt.Fprintf(out, "  - %s\n", u)
		}
	}
	return 0
}

func cmdPush(cfgOverride string, args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("push", flag.ContinueOnError)
	fs.SetOutput(errOut)
	only := fs.String("only", "", "Sincronizar solo un UUID (o prefijo único)")
	dryRun := fs.Bool("dry-run", false, "Mostrar qué se exportaría sin escribir nada")
	noGitPush := fs.Bool("no-git-push", false, "Hacer commit local en repo_path sin ejecutar git push")
	includeThinking := fs.Bool("include-thinking", false, "Incluir bloques de razonamiento en los .md")
	force := fs.Bool("force", false, "Re-exportar aunque no hayan cambiado")
	msg := fs.String("message", "", "Mensaje personalizado para el commit Git")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, _, err := resolveAndLoadConfig(cfgOverride)
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Out = out
	eng.Err = errOut

	rep, err := eng.Push(syncer.PushOptions{
		OnlyUUID:        *only,
		DryRun:          *dryRun,
		NoGitPush:       *noGitPush,
		IncludeThinking: *includeThinking,
		Force:           *force,
		CommitMessage:   *msg,
	})
	if err != nil {
		fmt.Fprintf(errOut, "Error en push: %v\n", err)
		return 1
	}

	prefix := ""
	if *dryRun {
		prefix = "[DRY-RUN] "
	}
	fmt.Fprintf(out, "%sPush completado: %d exportada(s), %d sin cambios, %d proyecto(s) actualizado(s).\n",
		prefix, len(rep.Exported), len(rep.SkippedUnchanged), rep.ProjectsExported)
	if c := rep.Customizations; c != nil {
		fmt.Fprintf(out, "%sPersonalizaciones: %d regla(s), %d archivo(s) de skills, plugins-manifest=%v, mcp=%v\n",
			prefix, c.RulesExported, c.SkillFilesExported, c.PluginsManifestUpdated, c.MCPExported)
	}
	if !*dryRun {
		fmt.Fprintf(out, "Git commit: %v | Git push: %v\n", rep.Committed, rep.Pushed)
	}
	if len(rep.UnmappedURIs) > 0 {
		fmt.Fprintln(out, "\n[AVISO] Algunas rutas no coincidieron con 'roots' en config.yaml:")
		for _, u := range rep.UnmappedURIs {
			fmt.Fprintf(out, "  - %s\n", u)
		}
	}
	return 0
}

func cmdPull(cfgOverride string, args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("pull", flag.ContinueOnError)
	fs.SetOutput(errOut)
	only := fs.String("only", "", "Importar solo un UUID (o prefijo único)")
	dryRun := fs.Bool("dry-run", false, "Simular pull sin modificar ~/.gemini/")
	noBackup := fs.Bool("no-backup", false, "Omitir respaldo automático pre-sync")
	forceOverwrite := fs.Bool("force-overwrite", false, "Sobreescribir incluso si la versión local es más reciente")
	refreshHubCache := fs.Bool("refresh-hub-cache", false, "Eliminar agyhub_summaries_proto.pb (respaldado) para regenerar caché UI")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, _, err := resolveAndLoadConfig(cfgOverride)
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Out = out
	eng.Err = errOut

	rep, err := eng.Pull(syncer.PullOptions{
		OnlyUUID:        *only,
		DryRun:          *dryRun,
		NoBackup:        *noBackup,
		ForceOverwrite:  *forceOverwrite,
		RefreshHubCache: *refreshHubCache,
	})
	if err != nil {
		fmt.Fprintf(errOut, "Error en pull: %v\n", err)
		return 1
	}

	prefix := ""
	if *dryRun {
		prefix = "[DRY-RUN] "
	}
	if rep.BackupPath != "" {
		fmt.Fprintf(out, "Backup pre-sync creado en: %s\n", rep.BackupPath)
	}
	fmt.Fprintf(out, "%sPull resumen: %d nuevas, %d actualizadas, %d omitidas.\n",
		prefix, rep.ImportedCount, rep.UpdatedCount, rep.SkippedCount)

	if rep.ProjectPlan != nil {
		if len(rep.ProjectPlan.NewProjects) > 0 {
			fmt.Fprintf(out, "%sProyectos nuevos: %d\n", prefix, len(rep.ProjectPlan.NewProjects))
			for _, p := range rep.ProjectPlan.NewProjects {
				fmt.Fprintf(out, "  + %s (%s)\n", p.Name, p.ID)
			}
		}
		if len(rep.ProjectPlan.Deduplicated) > 0 {
			fmt.Fprintf(out, "%sProyectos deduplicados (reutilizando ID local): %d\n", prefix, len(rep.ProjectPlan.Deduplicated))
			for _, d := range rep.ProjectPlan.Deduplicated {
				fmt.Fprintf(out, "  ~ %s: %s -> %s\n", d.Name, d.RemoteID, d.LocalID)
			}
		}
	}

	for _, act := range rep.Actions {
		if act.Action == syncer.PullSkipUnchanged {
			continue
		}
		title := act.Title
		if title == "" {
			title = "(sin título)"
		}
		fmt.Fprintf(out, "  [%s] %s — %s (%s)\n", act.Action, act.ConversationID, title, act.Reason)
	}

	if c := rep.Customizations; c != nil && (c.ImportedCount > 0 || c.UpdatedCount > 0 || len(c.Actions) > 0) {
		fmt.Fprintf(out, "%sPersonalizaciones: %d nuevas, %d actualizadas, %d omitidas.\n",
			prefix, c.ImportedCount, c.UpdatedCount, c.SkippedCount)
		for _, act := range c.Actions {
			if act.Action == customizations.ActionSkipUnchanged {
				continue
			}
			fmt.Fprintf(out, "  [%s:%s] %s (%s)\n", act.Category, act.Action, act.RelPath, act.Reason)
		}
	}

	if rep.HubCacheRefreshed {
		fmt.Fprintln(out, "Caché UI (agyhub_summaries_proto.pb) limpiado; Antigravity lo regenerará al iniciar.")
	}
	if len(rep.UnmappedURIs) > 0 {
		fmt.Fprintln(out, "\n[AVISO] Algunas rutas no coincidieron con 'roots' en config.yaml:")
		for _, u := range rep.UnmappedURIs {
			fmt.Fprintf(out, "  - %s\n", u)
		}
	}
	return 0
}

func cmdExportMD(cfgOverride string, args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("export-md", flag.ContinueOnError)
	fs.SetOutput(errOut)
	outDir := fs.String("out", "./agysync-markdown-export", "Directorio de salida para archivos Markdown")
	only := fs.String("only", "", "Exportar solo un UUID (o prefijo único)")
	includeThinking := fs.Bool("include-thinking", false, "Incluir bloques de razonamiento")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	var cfg *config.Config
	var err error
	if cfgOverride != "" {
		cfg, _, err = resolveAndLoadConfig(cfgOverride)
	} else {
		p, pErr := config.DefaultConfigPath()
		if pErr == nil {
			if _, stErr := os.Stat(p); stErr == nil {
				cfg, err = config.Load(p)
			} else {
				cfg, err = config.DefaultConfig()
			}
		} else {
			cfg, err = config.DefaultConfig()
		}
	}
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Out = out
	eng.Err = errOut

	paths, err := eng.ExportMarkdownOnly(*outDir, *only, *includeThinking)
	if err != nil {
		fmt.Fprintf(errOut, "Error exportando Markdown: %v\n", err)
		return 1
	}
	fmt.Fprintf(out, "Exportados %d archivo(s) Markdown en %s\n", len(paths), *outDir)
	return 0
}

func cmdRestoreBackup(cfgOverride string, args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("restore-backup", flag.ContinueOnError)
	fs.SetOutput(errOut)
	keepCreated := fs.Bool("keep-created", false, "Mantener archivos nuevos creados durante ese pull")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	cfg, _, err := resolveAndLoadConfig(cfgOverride)
	if err != nil {
		fmt.Fprintf(errOut, "Error: %v\n", err)
		return 1
	}

	pos := fs.Args()
	if len(pos) == 0 || pos[0] == "list" {
		list, err := safety.ListBackups(cfg.BackupDir)
		if err != nil {
			fmt.Fprintf(errOut, "Error listando backups: %v\n", err)
			return 1
		}
		if len(list) == 0 {
			fmt.Fprintf(out, "No hay backups pre-sync en %s\n", cfg.BackupDir)
			return 0
		}
		fmt.Fprintf(out, "Backups disponibles en %s:\n", cfg.BackupDir)
		for _, b := range list {
			fmt.Fprintf(out, "  - %s  (%s, %d elementos)\n", b.Timestamp, b.CreatedAt.Format("2006-01-02 15:04:05 UTC"), b.FileCount)
		}
		return 0
	}

	info, err := safety.CheckAntigravityRunning(cfg.AntigravityDir)
	if err == nil && info != nil {
		fmt.Fprintf(errOut, "Error: Antigravity está en ejecución (%s). Ciérralo antes de restaurar.\n", info.Reason)
		return 1
	}

	target := pos[0]
	var backupPath string
	if target == "latest" {
		list, err := safety.ListBackups(cfg.BackupDir)
		if err != nil || len(list) == 0 {
			fmt.Fprintf(errOut, "Error: no hay backups disponibles para restaurar.\n")
			return 1
		}
		backupPath = list[0].Path
	} else {
		backupPath = filepath.Join(cfg.BackupDir, target)
	}

	if err := safety.RestoreBackup(backupPath, !*keepCreated); err != nil {
		fmt.Fprintf(errOut, "Error restaurando %s: %v\n", backupPath, err)
		return 1
	}
	fmt.Fprintf(out, "Respaldo restaurado exitosamente desde %s\n", backupPath)
	return 0
}

func cmdDoctor(cfgOverride string, args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(errOut)
	if err := fs.Parse(args); err != nil {
		return 2
	}

	hasError := false
	okf := func(format string, a ...any) { fmt.Fprintf(out, "[OK]     "+format+"\n", a...) }
	warnf := func(format string, a ...any) { fmt.Fprintf(out, "[AVISO]  "+format+"\n", a...) }
	errf := func(format string, a ...any) { hasError = true; fmt.Fprintf(out, "[ERROR]  "+format+"\n", a...) }

	if gitVer, err := gitrepo.CheckGitInstalled(); err != nil {
		errf("git: %v", err)
	} else {
		okf("git instalado: %s", gitVer)
	}

	cfg, cfgPath, err := resolveAndLoadConfig(cfgOverride)
	if err != nil {
		errf("config: %v", err)
		return 1
	}
	okf("config cargada: %s (máquina=%s)", cfgPath, cfg.MachineName)

	if st, err := os.Stat(cfg.AntigravityDir); err != nil || !st.IsDir() {
		errf("antigravity_dir no encontrado: %s", cfg.AntigravityDir)
	} else {
		okf("antigravity_dir: %s", cfg.AntigravityDir)
	}

	if info, err := safety.CheckAntigravityRunning(cfg.AntigravityDir); err != nil {
		warnf("no se pudo comprobar daemon: %v", err)
	} else if info != nil {
		warnf("Antigravity está ejecutándose (%s) — ciérralo antes de hacer pull", info.Reason)
	} else {
		okf("Antigravity cerrado (listo para push o pull)")
	}

	sumDB := filepath.Join(cfg.AntigravityDir, "conversation_summaries.db")
	if _, err := os.Stat(sumDB); err == nil {
		if err := store.CheckIntegrity(sumDB); err != nil {
			errf("conversation_summaries.db: %v", err)
		} else {
			sums, err := store.ReadAllSummaries(sumDB)
			if err != nil {
				errf("leer conversation_summaries.db: %v", err)
			} else {
				okf("conversation_summaries.db íntegra (%d conversaciones)", len(sums))
				mapper := pathmap.New(cfg.Roots, "")
				for _, s := range sums {
					for _, u := range s.WorkspaceURIs {
						mapper.ToPortable(u)
					}
				}
				if unmapped := mapper.Unmapped(); len(unmapped) > 0 {
					warnf("%d URI(s) sin raíz en config.yaml (ej: %s)", len(unmapped), unmapped[0])
				} else {
					okf("todas las URIs de workspace coinciden con 'roots'")
				}
			}
		}
	} else {
		warnf("conversation_summaries.db aún no existe en %s", sumDB)
	}

	// Check individual conversation DB integrity (read-only PRAGMA integrity_check).
	convsDir := filepath.Join(cfg.AntigravityDir, "conversations")
	if entries, err := os.ReadDir(convsDir); err == nil {
		var totalDB, badDB int
		for _, ent := range entries {
			if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".db") {
				continue
			}
			totalDB++
			if err := store.CheckIntegrity(filepath.Join(convsDir, ent.Name())); err != nil {
				badDB++
				errf("DB corrupta %s: %v", ent.Name(), err)
			}
		}
		if badDB == 0 {
			okf("conversaciones SQLite verificadas: %d/%d íntegras", totalDB, totalDB)
		}
	}

	// Check global customizations (rules, skills, plugins inventory, mcp_config opt-in).
	if custSt, err := customizations.Status(customizations.Options{
		MachineName:            cfg.MachineName,
		GeminiDir:              cfg.GeminiDir,
		ConfigDir:              cfg.ConfigDir,
		RepoDir:                cfg.RepoPath,
		IncludeRules:           cfg.Sync.GlobalRulesEnabled(),
		IncludeSkills:          cfg.Sync.GlobalSkillsEnabled(),
		IncludePluginsManifest: cfg.Sync.PluginsManifestEnabled(),
		IncludeMCPConfig:       cfg.Sync.MCPConfigEnabled(),
		MaxFileSizeBytes:       int64(cfg.Sync.MaxFileSizeMB) * 1024 * 1024,
	}); err == nil {
		mcpMode := "desactivado"
		if cfg.Sync.MCPConfigEnabled() {
			mcpMode = "activado"
		}
		okf("personalizaciones globales: reglas=%v | skills=%d (%s) | plugins=%d | mcp_config=%s",
			custSt.LocalRules, len(custSt.LocalSkills), strings.Join(custSt.LocalSkills, ", "), custSt.PluginsCount, mcpMode)
	}

	// Check repo remote connectivity if initialized.
	if _, err := os.Stat(filepath.Join(cfg.RepoPath, ".git")); err == nil {
		if gitrepo.HasRemote(cfg.RepoPath, "origin") {
			if err := gitrepo.CheckRemoteAccess(cfg.RepoPath); err != nil {
				warnf("remoto Git no accesible (%s): %v", cfg.RemoteURL, err)
			} else {
				okf("conexión remota GitHub verificada (%s)", cfg.RepoPath)
			}
		} else {
			warnf("repo local sin remoto 'origin': %s", cfg.RepoPath)
		}
	} else {
		warnf("repo_path aún no clonado: %s (se clonará en el primer push/pull)", cfg.RepoPath)
	}

	if hasError {
		return 1
	}
	return 0
}

func promptLine(r *bufio.Reader, out io.Writer, label, fallback string) string {
	fmt.Fprintf(out, "%s: ", label)
	line, err := r.ReadString('\n')
	if err != nil && len(line) == 0 {
		return fallback
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return fallback
	}
	return line
}

func isAffirmative(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "s" || s == "si" || s == "sí" || s == "y" || s == "yes"
}

func printRoots(w io.Writer, roots map[string]string) {
	keys := make([]string, 0, len(roots))
	for k := range roots {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(w, "  - %-14s => %s\n", k, roots[k])
	}
}

func printBriefList(w io.Writer, heading string, items []syncer.ConvBrief) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s (%d):\n", heading, len(items))
	for _, it := range items {
		title := it.Title
		if title == "" {
			title = "(sin título)"
		}
		fmt.Fprintf(w, "  - %s  %s (pasos=%d)\n", it.ID, title, it.StepCount)
	}
}
