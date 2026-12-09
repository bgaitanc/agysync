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
	"runtime/debug"
	"sort"
	"strings"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/gitrepo"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/syncer"
)

var version = "dev"

var (
	errConfigRequiresPath = errors.New("config flag requires a path")
	errLangRequiresValue  = errors.New("lang flag requires a value")
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, in io.Reader, out, errOut io.Writer) int {
	cfgPathOverride, langFlag, rest, flagErr := extractGlobalFlags(args)

	peekPath := cfgPathOverride
	if peekPath == "" {
		if p, err := config.DefaultConfigPath(); err == nil {
			peekPath = p
		}
	}
	peekLang := ""
	if peekPath != "" {
		peekLang = config.PeekLanguage(peekPath)
	}

	fallbackLoc, _ := i18n.Resolve("", os.Getenv(config.EnvLanguage), peekLang)
	fallbackTr := i18n.New(fallbackLoc)

	if flagErr != nil {
		var msg string
		switch {
		case errors.Is(flagErr, errConfigRequiresPath):
			msg = fallbackTr.T(i18n.KeyCLIConfigRequiresPath)
		case errors.Is(flagErr, errLangRequiresValue):
			msg = fallbackTr.T(i18n.KeyCLILangRequiresValue)
		default:
			msg = flagErr.Error()
		}
		fmt.Fprintln(errOut, fallbackTr.T(i18n.KeyCLIErrorPrefix, msg))
		return 2
	}

	locale, langErr := i18n.Resolve(langFlag, os.Getenv(config.EnvLanguage), peekLang)
	if langErr != nil {
		fmt.Fprintln(errOut, fallbackTr.T(i18n.KeyCLIErrorPrefix, fallbackTr.T(i18n.KeyCLIUnsupportedLang, langFlag)))
		return 2
	}
	tr := i18n.New(locale)

	if len(rest) == 0 {
		printUsage(out, tr)
		return 0
	}

	sub := rest[0]
	subArgs := rest[1:]

	switch sub {
	case "-h", "--help", "help":
		printUsage(out, tr)
		return 0
	case "version", "--version", "-v":
		fmt.Fprintf(out, "agysync %s (%s/%s)\n", effectiveVersion(), runtime.GOOS, runtime.GOARCH)
		return 0
	case "init":
		return cmdInit(cfgPathOverride, langFlag, subArgs, in, out, errOut, tr)
	case "config":
		return cmdConfig(cfgPathOverride, langFlag, subArgs, out, errOut, tr)
	case "status":
		return cmdStatus(cfgPathOverride, subArgs, out, errOut, tr)
	case "push":
		return cmdPush(cfgPathOverride, subArgs, out, errOut, tr)
	case "pull":
		return cmdPull(cfgPathOverride, subArgs, out, errOut, tr)
	case "export-md":
		return cmdExportMD(cfgPathOverride, subArgs, out, errOut, tr)
	case "restore-backup":
		return cmdRestoreBackup(cfgPathOverride, subArgs, out, errOut, tr)
	case "doctor":
		return cmdDoctor(cfgPathOverride, subArgs, out, errOut, tr)
	default:
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIUnknownSubcommand, sub))
		fmt.Fprintln(errOut)
		printUsage(errOut, tr)
		return 2
	}
}

func printUsage(w io.Writer, tr *i18n.Translator) {
	fmt.Fprint(w, tr.T(i18n.KeyCLIUsage))
}

func effectiveVersion() string {
	info, _ := debug.ReadBuildInfo()
	return resolveVersion(version, info)
}

func resolveVersion(ldflagsVersion string, info *debug.BuildInfo) string {
	if v := strings.TrimSpace(ldflagsVersion); v != "" && v != "dev" {
		return v
	}
	if info != nil {
		if v := strings.TrimSpace(info.Main.Version); v != "" && v != "(devel)" {
			return v
		}
		var rev, modified string
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				rev = strings.TrimSpace(s.Value)
			case "vcs.modified":
				modified = strings.TrimSpace(s.Value)
			}
		}
		if rev != "" {
			if len(rev) > 7 {
				rev = rev[:7]
			}
			if modified == "true" {
				return "dev-" + rev + "-dirty"
			}
			return "dev-" + rev
		}
	}
	return "dev"
}

func newFlagSet(name string, headerKey i18n.Key, tr *i18n.Translator, errOut io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.Usage = func() {
		fmt.Fprintln(errOut, tr.T(headerKey))
		fmt.Fprintln(errOut)
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIOptionsHeader))
		fs.PrintDefaults()
	}
	return fs
}

func parseFlags(fs *flag.FlagSet, args []string) (done bool, code int) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return true, 0
		}
		return true, 2
	}
	return false, 0
}

func extractGlobalFlags(args []string) (cfgPath string, lang string, rest []string, err error) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		if a == "--config" || a == "-config" {
			if i+1 >= len(args) {
				return "", "", nil, errConfigRequiresPath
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
		if a == "--lang" || a == "-lang" {
			if i+1 >= len(args) {
				return "", "", nil, errLangRequiresValue
			}
			lang = args[i+1]
			i++
			continue
		}
		if strings.HasPrefix(a, "--lang=") {
			lang = strings.TrimPrefix(a, "--lang=")
			continue
		}
		if strings.HasPrefix(a, "-lang=") {
			lang = strings.TrimPrefix(a, "-lang=")
			continue
		}
		rest = append(rest, a)
	}
	return cfgPath, lang, rest, nil
}

func resolveAndLoadConfig(cfgOverride string, tr *i18n.Translator) (*config.Config, string, error) {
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
		return nil, p, fmt.Errorf("%w\n%s", err, tr.T(i18n.KeyCLIRunInitFirst))
	}
	return cfg, p, nil
}

func cmdInit(cfgOverride, langFlag string, args []string, in io.Reader, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("init", i18n.KeyInitUsageHeader, tr, errOut)
	remote := fs.String("remote", "", tr.T(i18n.KeyInitFlagRemote))
	machine := fs.String("machine", "", tr.T(i18n.KeyInitFlagMachine))
	repoPath := fs.String("repo-path", "", tr.T(i18n.KeyInitFlagRepoPath))
	branch := fs.String("branch", "", tr.T(i18n.KeyInitFlagBranch))
	agyDir := fs.String("antigravity-dir", "", tr.T(i18n.KeyInitFlagAgyDir))
	cfgDir := fs.String("config-dir", "", tr.T(i18n.KeyInitFlagCfgDir))
	nonInteractive := fs.Bool("non-interactive", false, tr.T(i18n.KeyInitFlagNonInteractive))
	force := fs.Bool("force", false, tr.T(i18n.KeyInitFlagForce))
	if done, code := parseFlags(fs, args); done {
		return code
	}

	cfgPath := cfgOverride
	if cfgPath == "" {
		var err error
		cfgPath, err = config.DefaultConfigPath()
		if err != nil {
			fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
			return 1
		}
	}

	if _, err := os.Stat(cfgPath); err == nil && !*force {
		if *nonInteractive {
			fmt.Fprintln(errOut, tr.T(i18n.KeyInitFileExists, cfgPath))
			return 1
		}
	}

	cfg, err := config.DefaultConfig()
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}
	if strings.TrimSpace(langFlag) != "" {
		if normLoc, ok := i18n.Normalize(langFlag); ok {
			cfg.Language = string(normLoc)
		}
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
			ans := promptLine(reader, out, tr.T(i18n.KeyInitPromptOverwrite, cfgPath), "n")
			if !isAffirmative(ans) {
				fmt.Fprintln(out, tr.T(i18n.KeyInitCancelled))
				return 0
			}
		}

		for {
			langAns := promptLine(reader, out, tr.T(i18n.KeyInitPromptLanguage, cfg.Language), cfg.Language)
			if normLoc, ok := i18n.Normalize(langAns); ok {
				cfg.Language = string(normLoc)
				tr = i18n.New(normLoc)
				break
			}
			fmt.Fprintln(out, tr.T(i18n.KeyInitInvalidLanguage, langAns))
		}

		cfg.MachineName = promptLine(reader, out, tr.T(i18n.KeyInitPromptMachine, cfg.MachineName), cfg.MachineName)
		cfg.RemoteURL = promptLine(reader, out, tr.T(i18n.KeyInitPromptRemoteURL, cfg.RemoteURL), cfg.RemoteURL)
		cfg.RepoPath = promptLine(reader, out, tr.T(i18n.KeyInitPromptRepoPath, cfg.RepoPath), cfg.RepoPath)

		fmt.Fprintln(out)
		fmt.Fprintln(out, tr.T(i18n.KeyInitDetectedRoots))
		printRoots(out, cfg.Roots)
		extra := promptLine(reader, out, tr.T(i18n.KeyInitPromptAddRoot), "")
		for strings.TrimSpace(extra) != "" {
			if k, v, ok := strings.Cut(extra, "="); ok {
				k = strings.TrimSpace(k)
				v = strings.TrimSpace(v)
				if k != "" && v != "" {
					cfg.Roots[k] = v
				}
			} else {
				fmt.Fprintln(out, tr.T(i18n.KeyInitInvalidRootFormat))
			}
			extra = promptLine(reader, out, tr.T(i18n.KeyInitPromptAnotherRoot), "")
		}
	}

	if err := config.Save(cfgPath, cfg); err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyInitErrSavingConfig, err))
		return 1
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, tr.T(i18n.KeyInitSavedConfig, cfgPath))
	fmt.Fprintln(out, tr.T(i18n.KeyInitConfiguredRoots))
	printRoots(out, cfg.Roots)

	if cfg.RemoteURL != "" && !*nonInteractive {
		reader := bufio.NewReader(in)
		ans := promptLine(reader, out, tr.T(i18n.KeyInitPromptCloneRepo), "y")
		if isAffirmative(ans) {
			if err := gitrepo.EnsureRepo(cfg.RepoPath, cfg.RemoteURL, cfg.Branch); err != nil {
				fmt.Fprintln(errOut, tr.T(i18n.KeyInitWarnPrepareRepo, err))
				return 1
			}
			fmt.Fprintln(out, tr.T(i18n.KeyInitRepoReady, cfg.RepoPath))
		}
	}
	return 0
}

func cmdConfig(cfgOverride, langFlag string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(out, tr.T(i18n.KeyConfigUsageHeader))
		return 0
	}

	action := args[0]
	actionArgs := args[1:]
	switch action {
	case "list":
		return cmdConfigList(cfgOverride, actionArgs, out, errOut, tr)
	case "get":
		return cmdConfigGet(cfgOverride, actionArgs, out, errOut, tr)
	case "set":
		return cmdConfigSet(cfgOverride, langFlag, actionArgs, out, errOut, tr)
	case "unset":
		return cmdConfigUnset(cfgOverride, langFlag, actionArgs, out, errOut, tr)
	default:
		fmt.Fprintln(errOut, tr.T(i18n.KeyConfigUnknownAction, action))
		fmt.Fprintln(errOut)
		fmt.Fprintln(errOut, tr.T(i18n.KeyConfigUsageHeader))
		return 2
	}
}

func cmdConfigList(cfgOverride string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("config list", i18n.KeyConfigListUsageHeader, tr, errOut)
	if done, code := parseFlags(fs, args); done {
		return code
	}
	if len(fs.Args()) != 0 {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigListArgsErr)))
		return 2
	}

	cfg, _, err := resolveAndLoadConfig(cfgOverride, tr)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}

	for _, e := range config.ListEntries(cfg) {
		fmt.Fprintf(out, "%s=%s\n", e.Key, e.Value)
	}
	return 0
}

func cmdConfigGet(cfgOverride string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("config get", i18n.KeyConfigGetUsageHeader, tr, errOut)
	if done, code := parseFlags(fs, args); done {
		return code
	}
	pos := fs.Args()
	if len(pos) != 1 {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigGetArgsErr)))
		return 2
	}

	key := strings.TrimSpace(pos[0])
	cfg, _, err := resolveAndLoadConfig(cfgOverride, tr)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}

	val, err := config.GetValue(cfg, key)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, formatConfigKeyError(err, key, tr)))
		return 1
	}
	fmt.Fprintln(out, val)
	return 0
}

func cmdConfigSet(cfgOverride, langFlag string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("config set", i18n.KeyConfigSetUsageHeader, tr, errOut)
	if done, code := parseFlags(fs, args); done {
		return code
	}
	pos := fs.Args()
	var key, val string
	switch len(pos) {
	case 2:
		key, val = pos[0], pos[1]
	case 1:
		k, v, ok := strings.Cut(pos[0], "=")
		if !ok {
			fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigSetArgsErr)))
			return 2
		}
		key, val = k, v
	default:
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigSetArgsErr)))
		return 2
	}

	key = strings.TrimSpace(key)
	cfg, cfgPath, err := resolveAndLoadConfig(cfgOverride, tr)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}

	normVal, err := config.SetValue(cfg, key, val)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, formatConfigKeyError(err, key, tr)))
		return 1
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyInitErrSavingConfig, err))
		return 1
	}

	if key == "language" && strings.TrimSpace(langFlag) == "" && strings.TrimSpace(os.Getenv(config.EnvLanguage)) == "" {
		if loc, err := i18n.Resolve("", "", cfg.Language); err == nil {
			tr = i18n.New(loc)
		}
	}

	fmt.Fprintln(out, tr.T(i18n.KeyConfigUpdated, key, normVal, cfgPath))
	if key == "remote_url" {
		warnIfGitOriginDiffers(out, cfg, tr)
	}
	return 0
}

func cmdConfigUnset(cfgOverride, langFlag string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("config unset", i18n.KeyConfigUnsetUsageHeader, tr, errOut)
	if done, code := parseFlags(fs, args); done {
		return code
	}
	pos := fs.Args()
	if len(pos) != 1 {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigUnsetArgsErr)))
		return 2
	}

	key := strings.TrimSpace(pos[0])
	cfg, cfgPath, err := resolveAndLoadConfig(cfgOverride, tr)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}

	removed, newVal, err := config.UnsetValue(cfg, key)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, formatConfigKeyError(err, key, tr)))
		return 1
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyInitErrSavingConfig, err))
		return 1
	}

	if key == "language" && strings.TrimSpace(langFlag) == "" && strings.TrimSpace(os.Getenv(config.EnvLanguage)) == "" {
		if loc, err := i18n.Resolve("", "", cfg.Language); err == nil {
			tr = i18n.New(loc)
		}
	}

	switch {
	case removed:
		fmt.Fprintln(out, tr.T(i18n.KeyConfigRootRemoved, key, cfgPath))
	case newVal == "":
		fmt.Fprintln(out, tr.T(i18n.KeyConfigCleared, key, cfgPath))
	default:
		fmt.Fprintln(out, tr.T(i18n.KeyConfigResetDefault, key, newVal, cfgPath))
	}

	if key == "remote_url" {
		warnIfGitOriginDiffers(out, cfg, tr)
	}
	return 0
}

func warnIfGitOriginDiffers(out io.Writer, cfg *config.Config, tr *i18n.Translator) {
	if _, err := os.Stat(filepath.Join(cfg.RepoPath, ".git")); err != nil {
		return
	}
	gitURL, err := gitrepo.RemoteURL(cfg.RepoPath, "origin")
	if err != nil || gitURL == "" || gitURL == cfg.RemoteURL {
		return
	}
	if cfg.RemoteURL == "" {
		fmt.Fprintln(out, tr.T(i18n.KeyConfigWarnRemoteStillSet, cfg.RepoPath, gitURL))
		return
	}
	fmt.Fprintln(out, tr.T(i18n.KeyConfigWarnRemoteMismatch, cfg.RepoPath, gitURL, cfg.RepoPath, cfg.RemoteURL))
}

func formatConfigKeyError(err error, key string, tr *i18n.Translator) string {
	switch {
	case errors.Is(err, config.ErrUnknownKey):
		return tr.T(i18n.KeyConfigErrUnknownKey, key)
	case errors.Is(err, config.ErrRootNotFound):
		return tr.T(i18n.KeyConfigErrRootNotFound, key)
	case errors.Is(err, config.ErrInvalidRootName):
		return tr.T(i18n.KeyConfigErrInvalidRootName, key)
	case errors.Is(err, config.ErrInvalidValue):
		detail := strings.TrimPrefix(err.Error(), config.ErrInvalidValue.Error()+": ")
		return tr.T(i18n.KeyConfigErrInvalidValue, key, detail)
	default:
		return err.Error()
	}
}

func cmdStatus(cfgOverride string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("status", i18n.KeyStatusUsageHeader, tr, errOut)
	if done, code := parseFlags(fs, args); done {
		return code
	}

	cfg, cfgPath, err := resolveAndLoadConfig(cfgOverride, tr)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}
	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.Out = out
	eng.Err = errOut

	rep, err := eng.Status()
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}

	fmt.Fprintln(out, tr.T(i18n.KeyStatusMachine, cfg.MachineName, runtime.GOOS))
	fmt.Fprintln(out, tr.T(i18n.KeyStatusConfig, cfgPath))
	fmt.Fprintln(out, tr.T(i18n.KeyStatusRepoData, cfg.RepoPath, rep.RepoExists))
	if rep.Running != nil {
		fmt.Fprintln(out, tr.T(i18n.KeyStatusAgyRunning, rep.Running.FormatReason(tr)))
	} else {
		fmt.Fprintln(out, tr.T(i18n.KeyStatusAgyClosed))
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, tr.T(i18n.KeyStatusSummary, rep.LocalCount, rep.RepoCount, rep.SyncedCount))
	if c := rep.Customizations; c != nil {
		mcpState := tr.T(i18n.KeyStatusDisabled)
		if c.MCPEnabled {
			mcpState = tr.T(i18n.KeyStatusEnabled)
		}
		fmt.Fprintln(out, tr.T(i18n.KeyStatusCustomizations,
			len(c.LocalRules), len(c.RepoRules), len(c.LocalSkills), len(c.RepoSkills), c.PluginsCount, mcpState))
		if c.PendingPushFiles > 0 || c.PendingPullFiles > 0 {
			fmt.Fprintln(out, tr.T(i18n.KeyStatusCustPending, c.PendingPushFiles, c.PendingPullFiles))
		}
	}
	if rep.PendingPruneConvs > 0 || rep.PendingPruneProjects > 0 || rep.PendingPruneSkills > 0 || rep.PendingPruneFiles > 0 {
		fmt.Fprintln(out, tr.T(i18n.KeyStatusPendingPrunes,
			rep.PendingPruneConvs, rep.PendingPruneProjects, rep.PendingPruneSkills, rep.PendingPruneFiles))
	}

	printBriefList(out, tr.T(i18n.KeyStatusOnlyLocal), rep.OnlyLocal, tr)
	printBriefList(out, tr.T(i18n.KeyStatusOnlyRepo), rep.OnlyRepo, tr)
	printBriefList(out, tr.T(i18n.KeyStatusLocalNewer), rep.LocalNewer, tr)
	printBriefList(out, tr.T(i18n.KeyStatusRepoNewer), rep.RepoNewer, tr)

	if len(rep.UnmappedURIs) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, tr.T(i18n.KeyStatusUnmappedURIs))
		for _, u := range rep.UnmappedURIs {
			fmt.Fprintf(out, "  - %s\n", u)
		}
	}
	return 0
}

func cmdPush(cfgOverride string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("push", i18n.KeyPushUsageHeader, tr, errOut)
	only := fs.String("only", "", tr.T(i18n.KeyPushFlagOnly))
	dryRun := fs.Bool("dry-run", false, tr.T(i18n.KeyPushFlagDryRun))
	noGitPush := fs.Bool("no-git-push", false, tr.T(i18n.KeyPushFlagNoGitPush))
	includeThinking := fs.Bool("include-thinking", false, tr.T(i18n.KeyPushFlagIncThinking))
	force := fs.Bool("force", false, tr.T(i18n.KeyPushFlagForce))
	prune := fs.Bool("prune", false, tr.T(i18n.KeyPushFlagPrune))
	msg := fs.String("message", "", tr.T(i18n.KeyPushFlagMessage))
	if done, code := parseFlags(fs, args); done {
		return code
	}

	cfg, _, err := resolveAndLoadConfig(cfgOverride, tr)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.Out = out
	eng.Err = errOut

	rep, err := eng.Push(syncer.PushOptions{
		OnlyUUID:        *only,
		DryRun:          *dryRun,
		NoGitPush:       *noGitPush,
		IncludeThinking: *includeThinking,
		Force:           *force,
		Prune:           *prune,
		CommitMessage:   *msg,
	})
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyPushErr, err))
		if errors.Is(err, gitrepo.ErrGitCommitFailed) {
			fmt.Fprintln(errOut, tr.T(i18n.KeyPushGitCommitHint))
		}
		return 1
	}

	prefix := ""
	if *dryRun {
		prefix = "[DRY-RUN] "
	}
	fmt.Fprintln(out, tr.T(i18n.KeyPushCompleted, prefix, len(rep.Exported), len(rep.SkippedUnchanged), rep.ProjectsExported))
	if c := rep.Customizations; c != nil {
		fmt.Fprintln(out, tr.T(i18n.KeyPushCustomizations,
			prefix, c.RulesExported, c.SkillFilesExported, c.PluginsManifestUpdated, c.MCPExported))
	}
	if rep.PrunedTotal() > 0 {
		prunedSkills, prunedFiles := 0, 0
		if c := rep.Customizations; c != nil {
			prunedSkills = len(c.PrunedSkills)
			prunedFiles = len(c.PrunedFiles)
		}
		fmt.Fprintln(out, tr.T(i18n.KeyPushPruned,
			prefix, len(rep.PrunedConversations), len(rep.PrunedProjects), prunedSkills, prunedFiles))
		for _, id := range rep.PrunedConversations {
			fmt.Fprintf(out, "  - [conv] %s\n", id)
		}
		for _, id := range rep.PrunedProjects {
			fmt.Fprintf(out, "  - [project] %s\n", id)
		}
		if c := rep.Customizations; c != nil {
			for _, s := range c.PrunedSkills {
				fmt.Fprintf(out, "  - [skill] %s\n", s)
			}
			for _, f := range c.PrunedFiles {
				fmt.Fprintf(out, "  - [file] %s\n", f)
			}
		}
	}
	if !*dryRun {
		fmt.Fprintln(out, tr.T(i18n.KeyPushGitStatus, rep.Committed, rep.Pushed))
	}
	if len(rep.UnmappedURIs) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, tr.T(i18n.KeyPushUnmappedURIs))
		for _, u := range rep.UnmappedURIs {
			fmt.Fprintf(out, "  - %s\n", u)
		}
	}
	return 0
}

func cmdPull(cfgOverride string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("pull", i18n.KeyPullUsageHeader, tr, errOut)
	only := fs.String("only", "", tr.T(i18n.KeyPullFlagOnly))
	dryRun := fs.Bool("dry-run", false, tr.T(i18n.KeyPullFlagDryRun))
	noBackup := fs.Bool("no-backup", false, tr.T(i18n.KeyPullFlagNoBackup))
	forceOverwrite := fs.Bool("force-overwrite", false, tr.T(i18n.KeyPullFlagForceOver))
	refreshHubCache := fs.Bool("refresh-hub-cache", false, tr.T(i18n.KeyPullFlagRefreshHub))
	prune := fs.Bool("prune", false, tr.T(i18n.KeyPullFlagPrune))
	if done, code := parseFlags(fs, args); done {
		return code
	}

	cfg, _, err := resolveAndLoadConfig(cfgOverride, tr)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.Out = out
	eng.Err = errOut

	rep, err := eng.Pull(syncer.PullOptions{
		OnlyUUID:        *only,
		DryRun:          *dryRun,
		NoBackup:        *noBackup,
		ForceOverwrite:  *forceOverwrite,
		RefreshHubCache: *refreshHubCache,
		Prune:           *prune,
	})
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyPullErr, err))
		return 1
	}

	prefix := ""
	if *dryRun {
		prefix = "[DRY-RUN] "
	}
	if rep.BackupPath != "" {
		fmt.Fprintln(out, tr.T(i18n.KeyPullBackupCreated, rep.BackupPath))
	}
	fmt.Fprintln(out, tr.T(i18n.KeyPullSummary, prefix, rep.ImportedCount, rep.UpdatedCount, rep.SkippedCount))

	custPruned := 0
	if rep.Customizations != nil {
		custPruned = rep.Customizations.PrunedCount
	}
	projPruned := 0
	if rep.ProjectPlan != nil {
		for _, p := range rep.ProjectPlan.PrunedProjects {
			if !p.SkippedLocalNewer {
				projPruned++
			}
		}
	}
	if rep.PrunedCount > 0 || projPruned > 0 || custPruned > 0 {
		fmt.Fprintln(out, tr.T(i18n.KeyPullPruned, prefix, rep.PrunedCount, projPruned, custPruned))
	}

	if rep.ProjectPlan != nil {
		if len(rep.ProjectPlan.NewProjects) > 0 {
			fmt.Fprintln(out, tr.T(i18n.KeyPullNewProjects, prefix, len(rep.ProjectPlan.NewProjects)))
			for _, p := range rep.ProjectPlan.NewProjects {
				fmt.Fprintf(out, "  + %s (%s)\n", p.Name, p.ID)
			}
		}
		if len(rep.ProjectPlan.Deduplicated) > 0 {
			fmt.Fprintln(out, tr.T(i18n.KeyPullDedupProjects, prefix, len(rep.ProjectPlan.Deduplicated)))
			for _, d := range rep.ProjectPlan.Deduplicated {
				fmt.Fprintf(out, "  ~ %s: %s -> %s\n", d.Name, d.RemoteID, d.LocalID)
			}
		}
		if len(rep.ProjectPlan.RenamedProjects) > 0 {
			fmt.Fprintln(out, tr.T(i18n.KeyPullRenamedProjects, prefix, len(rep.ProjectPlan.RenamedProjects)))
			for _, r := range rep.ProjectPlan.RenamedProjects {
				fmt.Fprintf(out, "  ~ %s -> %s (%s)\n", r.OldName, r.NewName, r.ID)
			}
		}
		if len(rep.ProjectPlan.PrunedProjects) > 0 {
			if projPruned > 0 {
				fmt.Fprintln(out, tr.T(i18n.KeyPullPrunedProjects, prefix, projPruned))
			}
			for _, p := range rep.ProjectPlan.PrunedProjects {
				if p.SkippedLocalNewer {
					fmt.Fprintf(out, "  [skip_local_newer] %s (%s) — %s\n", p.Name, p.ID, tr.T(i18n.KeyProjReasonLocalNewer))
				} else {
					fmt.Fprintf(out, "  - %s (%s)\n", p.Name, p.ID)
				}
			}
		}
	}

	for _, act := range rep.Actions {
		if act.Action == syncer.PullSkipUnchanged {
			continue
		}
		title := act.Title
		if title == "" {
			title = tr.T(i18n.KeyCLIUntitled)
		}
		fmt.Fprintf(out, "  [%s] %s — %s (%s)\n", act.Action, act.ConversationID, title, act.Reason)
	}

	if c := rep.Customizations; c != nil && (c.ImportedCount > 0 || c.UpdatedCount > 0 || c.PrunedCount > 0 || len(c.Actions) > 0) {
		if c.PrunedCount > 0 {
			fmt.Fprintln(out, tr.T(i18n.KeyPullCustomizationsPruned, prefix, c.ImportedCount, c.UpdatedCount, c.PrunedCount, c.SkippedCount))
		} else {
			fmt.Fprintln(out, tr.T(i18n.KeyPullCustomizations, prefix, c.ImportedCount, c.UpdatedCount, c.SkippedCount))
		}
		for _, act := range c.Actions {
			if act.Action == customizations.ActionSkipUnchanged {
				continue
			}
			fmt.Fprintf(out, "  [%s:%s] %s (%s)\n", act.Category, act.Action, act.RelPath, act.Reason)
		}
	}

	if rep.HubCacheRefreshed {
		fmt.Fprintln(out, tr.T(i18n.KeyPullHubCacheRefreshed))
	}
	if len(rep.UnmappedURIs) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, tr.T(i18n.KeyPullUnmappedURIs))
		for _, u := range rep.UnmappedURIs {
			fmt.Fprintf(out, "  - %s\n", u)
		}
	}
	return 0
}

func cmdExportMD(cfgOverride string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("export-md", i18n.KeyExportUsageHeader, tr, errOut)
	outDir := fs.String("out", "./agysync-markdown-export", tr.T(i18n.KeyExportFlagOut))
	only := fs.String("only", "", tr.T(i18n.KeyExportFlagOnly))
	includeThinking := fs.Bool("include-thinking", false, tr.T(i18n.KeyExportFlagIncThinking))
	if done, code := parseFlags(fs, args); done {
		return code
	}

	var cfg *config.Config
	var err error
	if cfgOverride != "" {
		cfg, _, err = resolveAndLoadConfig(cfgOverride, tr)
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
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.Out = out
	eng.Err = errOut

	paths, err := eng.ExportMarkdownOnly(*outDir, *only, *includeThinking)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyExportErr, err))
		return 1
	}
	fmt.Fprintln(out, tr.T(i18n.KeyExportDone, len(paths), *outDir))
	return 0
}

func cmdRestoreBackup(cfgOverride string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("restore-backup", i18n.KeyBackupUsageHeader, tr, errOut)
	keepCreated := fs.Bool("keep-created", false, tr.T(i18n.KeyBackupFlagKeepCreated))
	if done, code := parseFlags(fs, args); done {
		return code
	}

	cfg, _, err := resolveAndLoadConfig(cfgOverride, tr)
	if err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyCLIErrorPrefix, err))
		return 1
	}

	pos := fs.Args()
	if len(pos) == 0 || pos[0] == "list" {
		list, err := safety.ListBackups(cfg.BackupDir)
		if err != nil {
			fmt.Fprintln(errOut, tr.T(i18n.KeyBackupErrList, err))
			return 1
		}
		if len(list) == 0 {
			fmt.Fprintln(out, tr.T(i18n.KeyBackupNoneFound, cfg.BackupDir))
			return 0
		}
		fmt.Fprintln(out, tr.T(i18n.KeyBackupAvailable, cfg.BackupDir))
		for _, b := range list {
			fmt.Fprintln(out, tr.T(i18n.KeyBackupItem, b.Timestamp, b.CreatedAt.Format("2006-01-02 15:04:05 UTC"), b.FileCount))
		}
		return 0
	}

	info, err := safety.CheckAntigravityRunning(cfg.AntigravityDir)
	if err == nil && info != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyBackupErrAgyRunning, info.FormatReason(tr)))
		return 1
	}

	target := pos[0]
	var backupPath string
	if target == "latest" {
		list, err := safety.ListBackups(cfg.BackupDir)
		if err != nil || len(list) == 0 {
			fmt.Fprintln(errOut, tr.T(i18n.KeyBackupErrNoneToRest))
			return 1
		}
		backupPath = list[0].Path
	} else {
		backupPath = filepath.Join(cfg.BackupDir, target)
	}

	if err := safety.RestoreBackup(backupPath, !*keepCreated); err != nil {
		fmt.Fprintln(errOut, tr.T(i18n.KeyBackupErrRestore, backupPath, err))
		return 1
	}
	fmt.Fprintln(out, tr.T(i18n.KeyBackupRestored, backupPath))
	return 0
}

func cmdDoctor(cfgOverride string, args []string, out, errOut io.Writer, tr *i18n.Translator) int {
	fs := newFlagSet("doctor", i18n.KeyDoctorUsageHeader, tr, errOut)
	if done, code := parseFlags(fs, args); done {
		return code
	}

	hasError := false
	okf := func(key i18n.Key, a ...any) { fmt.Fprintln(out, tr.T(i18n.KeyDoctorTagOK)+tr.T(key, a...)) }
	warnf := func(key i18n.Key, a ...any) { fmt.Fprintln(out, tr.T(i18n.KeyDoctorTagWarn)+tr.T(key, a...)) }
	errf := func(key i18n.Key, a ...any) {
		hasError = true
		fmt.Fprintln(out, tr.T(i18n.KeyDoctorTagError)+tr.T(key, a...))
	}

	if gitVer, err := gitrepo.CheckGitInstalled(); err != nil {
		errf(i18n.KeyDoctorGitErr, err)
	} else {
		okf(i18n.KeyDoctorGitOK, gitVer)
	}

	cfg, cfgPath, err := resolveAndLoadConfig(cfgOverride, tr)
	if err != nil {
		errf(i18n.KeyDoctorCfgErr, err)
		return 1
	}
	okf(i18n.KeyDoctorCfgOK, cfgPath, cfg.MachineName, tr.Locale())
	if strings.TrimSpace(cfg.Language) != "" {
		if _, ok := i18n.Normalize(cfg.Language); !ok {
			warnf(i18n.KeyDoctorLangInvalid, cfg.Language, tr.Locale())
		}
	}

	if st, err := os.Stat(cfg.AntigravityDir); err != nil || !st.IsDir() {
		errf(i18n.KeyDoctorAgyDirMissing, cfg.AntigravityDir)
	} else {
		okf(i18n.KeyDoctorAgyDirOK, cfg.AntigravityDir)
	}

	if info, err := safety.CheckAntigravityRunning(cfg.AntigravityDir); err != nil {
		warnf(i18n.KeyDoctorDaemonErr, err)
	} else if info != nil {
		warnf(i18n.KeyDoctorDaemonRunning, info.FormatReason(tr))
	} else {
		okf(i18n.KeyDoctorDaemonClosed)
	}

	sumDB := filepath.Join(cfg.AntigravityDir, "conversation_summaries.db")
	if _, err := os.Stat(sumDB); err == nil {
		if err := store.CheckIntegrity(sumDB); err != nil {
			errf(i18n.KeyDoctorSumDBErr, err)
		} else {
			sums, err := store.ReadAllSummaries(sumDB)
			if err != nil {
				errf(i18n.KeyDoctorSumDBReadErr, err)
			} else {
				okf(i18n.KeyDoctorSumDBOK, len(sums))
				mapper := pathmap.New(cfg.Roots, "")
				for _, s := range sums {
					for _, u := range s.WorkspaceURIs {
						mapper.ToPortable(u)
					}
				}
				if unmapped := mapper.Unmapped(); len(unmapped) > 0 {
					warnf(i18n.KeyDoctorURIsUnmapped, len(unmapped), unmapped[0])
				} else {
					okf(i18n.KeyDoctorURIsOK)
				}
			}
		}
	} else {
		warnf(i18n.KeyDoctorSumDBMissing, sumDB)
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
				errf(i18n.KeyDoctorConvDBCorrupt, ent.Name(), err)
			}
		}
		if badDB == 0 {
			okf(i18n.KeyDoctorConvDBOK, totalDB, totalDB)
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
		Translator:             tr,
	}); err == nil {
		mcpMode := tr.T(i18n.KeyStatusDisabled)
		if cfg.Sync.MCPConfigEnabled() {
			mcpMode = tr.T(i18n.KeyStatusEnabled)
		}
		okf(i18n.KeyDoctorCustOK,
			custSt.LocalRules, len(custSt.LocalSkills), strings.Join(custSt.LocalSkills, ", "), custSt.PluginsCount, mcpMode)
	}

	// Check repo remote connectivity if initialized.
	if _, err := os.Stat(filepath.Join(cfg.RepoPath, ".git")); err == nil {
		if gitrepo.HasRemote(cfg.RepoPath, "origin") {
			if err := gitrepo.CheckRemoteAccess(cfg.RepoPath); err != nil {
				warnf(i18n.KeyDoctorRemoteErr, cfg.RemoteURL, err)
			} else {
				okf(i18n.KeyDoctorRemoteOK, cfg.RepoPath)
			}
		} else {
			warnf(i18n.KeyDoctorNoOrigin, cfg.RepoPath)
		}
	} else {
		warnf(i18n.KeyDoctorRepoNotCloned, cfg.RepoPath)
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

func printBriefList(w io.Writer, heading string, items []syncer.ConvBrief, tr *i18n.Translator) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(w, "\n%s (%d):\n", heading, len(items))
	for _, it := range items {
		title := it.Title
		if title == "" {
			title = tr.T(i18n.KeyCLIUntitled)
		}
		fmt.Fprintf(w, "  - %s  %s (%s)\n", it.ID, title, tr.T(i18n.KeyStatusSteps, it.StepCount))
	}
}
