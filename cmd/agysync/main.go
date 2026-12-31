package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/spf13/pflag"

	manpages "github.com/bgaitanc/agysync/docs/man"
	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/gitrepo"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/syncer"
	"github.com/bgaitanc/agysync/internal/ui"
)

var version = "dev"

type globalOpts struct {
	cfgPath string
	lang    string
	color   string
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func resolveTranslator(cfgPath, langFlag string) (tr *i18n.Translator, fallbackTr *i18n.Translator, err error) {
	peekPath := cfgPath
	if peekPath == "" {
		if p, pErr := config.DefaultConfigPath(); pErr == nil {
			peekPath = p
		}
	}
	peekLang := ""
	if peekPath != "" {
		peekLang = config.PeekLanguage(peekPath)
	}

	fallbackLoc, _ := i18n.Resolve("", os.Getenv(config.EnvLanguage), peekLang)
	fallbackTr = i18n.New(fallbackLoc)

	locale, langErr := i18n.Resolve(langFlag, os.Getenv(config.EnvLanguage), peekLang)
	if langErr != nil {
		return nil, fallbackTr, langErr
	}
	return i18n.New(locale), fallbackTr, nil
}

func resolveColorMode(cfgPath, colorFlag string) (ui.Mode, ui.Mode, error) {
	peekPath := cfgPath
	if peekPath == "" {
		if p, pErr := config.DefaultConfigPath(); pErr == nil {
			peekPath = p
		}
	}
	peekColor := ""
	if peekPath != "" {
		peekColor = config.PeekColor(peekPath)
	}

	fallbackMode, _ := ui.ResolveMode("", os.Getenv(config.EnvColor), peekColor)
	mode, err := ui.ResolveMode(colorFlag, os.Getenv(config.EnvColor), peekColor)
	if err != nil {
		return fallbackMode, fallbackMode, err
	}
	return mode, fallbackMode, nil
}

func run(args []string, in io.Reader, out, errOut io.Writer) int {
	rootFS := pflag.NewFlagSet("agysync", pflag.ContinueOnError)
	rootFS.SetInterspersed(false)
	rootFS.SetOutput(io.Discard)
	rootFS.Usage = func() {}
	cfgFlag := rootFS.StringP("config", "c", "", "")
	langFlag := rootFS.StringP("lang", "l", "", "")
	colorFlag := rootFS.String("color", "", "")
	helpFlag := rootFS.BoolP("help", "h", false, "")
	verFlag := rootFS.BoolP("version", "v", false, "")

	if err := rootFS.Parse(args); err != nil {
		_, fallbackTr, _ := resolveTranslator(*cfgFlag, "")
		_, fallbackMode, _ := resolveColorMode(*cfgFlag, "")
		errStyle := ui.ForWriter(fallbackMode, errOut)
		fmt.Fprintln(errOut, errStyle.ErrorLine(fallbackTr.T(i18n.KeyCLIErrorPrefix, err)))
		return 2
	}

	tr, fallbackTr, langErr := resolveTranslator(*cfgFlag, *langFlag)
	colorMode, fallbackColorMode, colorErr := resolveColorMode(*cfgFlag, *colorFlag)
	if langErr != nil {
		errStyle := ui.ForWriter(colorMode, errOut)
		fmt.Fprintln(errOut, errStyle.ErrorLine(fallbackTr.T(i18n.KeyCLIErrorPrefix, fallbackTr.T(i18n.KeyCLIUnsupportedLang, *langFlag))))
		return 2
	}
	if colorErr != nil {
		errStyle := ui.ForWriter(fallbackColorMode, errOut)
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyCLIUnsupportedColor, *colorFlag))))
		return 2
	}

	outStyle := ui.ForWriter(colorMode, out)
	errStyle := ui.ForWriter(colorMode, errOut)

	if *helpFlag {
		printUsage(out, tr, outStyle)
		return 0
	}
	if *verFlag {
		printVersion(out, outStyle)
		return 0
	}

	rest := rootFS.Args()
	if len(rest) == 0 {
		printUsage(out, tr, outStyle)
		return 0
	}

	opts := globalOpts{cfgPath: *cfgFlag, lang: *langFlag, color: *colorFlag}
	sub := rest[0]
	subArgs := rest[1:]

	switch sub {
	case "help":
		var helpReq bool
		tr, outStyle, _, helpReq, code := parseTailGlobalFlags("help", opts, subArgs, tr, out, errOut, outStyle, errStyle)
		if code != 0 {
			return code
		}
		_ = helpReq
		printUsage(out, tr, outStyle)
		return 0
	case "version":
		tr, outStyle, _, helpReq, code := parseTailGlobalFlags("version", opts, subArgs, tr, out, errOut, outStyle, errStyle)
		if code != 0 {
			return code
		}
		if helpReq {
			printUsage(out, tr, outStyle)
			return 0
		}
		printVersion(out, outStyle)
		return 0
	case "init":
		return cmdInit(opts, subArgs, in, out, errOut, tr, outStyle, errStyle)
	case "config":
		return cmdConfig(opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "ignore":
		return cmdIgnore(opts, subArgs, in, out, errOut, tr, outStyle, errStyle)
	case "status":
		return cmdStatus(opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "push":
		return cmdPush(opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "pull":
		return cmdPull(opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "merge-projects":
		return cmdMergeProjects(opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "export-md":
		return cmdExportMD(opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "restore-backup":
		return cmdRestoreBackup(opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "doctor":
		return cmdDoctor(opts, subArgs, out, errOut, tr, outStyle, errStyle, colorMode)
	case "man":
		return cmdMan(opts, subArgs, out, errOut, tr, errStyle)
	default:
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIUnknownSubcommand, sub)))
		fmt.Fprintln(errOut)
		printUsage(errOut, tr, errStyle)
		return 2
	}
}

func printUsage(w io.Writer, tr *i18n.Translator, st *ui.Style) {
	fmt.Fprint(w, st.FormatUsage(tr.T(i18n.KeyCLIUsage)))
}

func printVersion(w io.Writer, st *ui.Style) {
	fmt.Fprintf(w, "%s %s %s\n",
		st.BoldGreen("agysync"),
		st.BoldCyan(effectiveVersion()),
		st.Dim(fmt.Sprintf("(%s/%s)", runtime.GOOS, runtime.GOARCH)))
}

func parseTailGlobalFlags(
	name string,
	opts globalOpts,
	args []string,
	tr *i18n.Translator,
	out, errOut io.Writer,
	outStyle, errStyle *ui.Style,
) (*i18n.Translator, *ui.Style, *ui.Style, bool, int) {
	if len(args) == 0 {
		return tr, outStyle, errStyle, false, 0
	}
	ctx := newSubFlagSet(name, tr, nil)
	if err := ctx.fs.Parse(args); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return tr, outStyle, errStyle, false, 2
	}
	if ctx.fs.Changed("config") {
		opts.cfgPath = *ctx.cfgFlag
	}
	if ctx.fs.Changed("lang") {
		opts.lang = *ctx.langFlag
	}
	if ctx.fs.Changed("color") {
		opts.color = *ctx.colorFlag
	}
	if ctx.fs.Changed("config") || ctx.fs.Changed("color") {
		resolvedMode, fallbackMode, colorErr := resolveColorMode(opts.cfgPath, opts.color)
		if colorErr != nil {
			errSt := ui.ForWriter(fallbackMode, errOut)
			fmt.Fprintln(errOut, errSt.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyCLIUnsupportedColor, opts.color))))
			return tr, outStyle, errStyle, false, 2
		}
		outStyle = ui.ForWriter(resolvedMode, out)
		errStyle = ui.ForWriter(resolvedMode, errOut)
	}
	if ctx.fs.Changed("config") || ctx.fs.Changed("lang") {
		resolved, fallbackTr, langErr := resolveTranslator(opts.cfgPath, opts.lang)
		if langErr != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(fallbackTr.T(i18n.KeyCLIErrorPrefix, fallbackTr.T(i18n.KeyCLIUnsupportedLang, opts.lang))))
			return tr, outStyle, errStyle, false, 2
		}
		tr = resolved
	}
	return tr, outStyle, errStyle, *ctx.helpFlag, 0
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

type subFlagContext struct {
	fs        *pflag.FlagSet
	cfgFlag   *string
	langFlag  *string
	colorFlag *string
	helpFlag  *bool
}

func newSubFlagSet(name string, tr *i18n.Translator, register func(fs *pflag.FlagSet, tr *i18n.Translator)) *subFlagContext {
	fs := pflag.NewFlagSet(name, pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.SortFlags = false
	fs.Usage = func() {}
	ctx := &subFlagContext{fs: fs}
	if register != nil {
		register(fs, tr)
	}
	ctx.cfgFlag = fs.StringP("config", "c", "", tr.T(i18n.KeyCLIFlagConfig))
	ctx.langFlag = fs.StringP("lang", "l", "", tr.T(i18n.KeyCLIFlagLang))
	ctx.colorFlag = fs.String("color", "", tr.T(i18n.KeyCLIFlagColor))
	ctx.helpFlag = fs.BoolP("help", "h", false, tr.T(i18n.KeyCLIFlagHelp))
	return ctx
}

func printSubUsage(fs *pflag.FlagSet, headerKey i18n.Key, tr *i18n.Translator, w io.Writer, st *ui.Style) {
	fmt.Fprintln(w, st.FormatUsage(tr.T(headerKey)))
	fmt.Fprintln(w)
	fmt.Fprint(w, st.FormatUsage(tr.T(i18n.KeyCLIOptionsHeader)+"\n"+fs.FlagUsages()))
}

func parseSubFlags(
	name string,
	headerKey i18n.Key,
	opts globalOpts,
	args []string,
	tr *i18n.Translator,
	out, errOut io.Writer,
	outStyle, errStyle *ui.Style,
	register func(fs *pflag.FlagSet, tr *i18n.Translator),
) (fs *pflag.FlagSet, outOpts globalOpts, outTr *i18n.Translator, resOutStyle, resErrStyle *ui.Style, colorMode ui.Mode, done bool, code int) {
	ctx := newSubFlagSet(name, tr, register)
	outOpts = opts
	outTr = tr
	resOutStyle = outStyle
	resErrStyle = errStyle
	colorMode, _, _ = resolveColorMode(opts.cfgPath, opts.color)

	if err := ctx.fs.Parse(args); err != nil {
		fmt.Fprintln(errOut, resErrStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		fmt.Fprintln(errOut)
		printSubUsage(ctx.fs, headerKey, tr, errOut, resErrStyle)
		return ctx.fs, outOpts, outTr, resOutStyle, resErrStyle, colorMode, true, 2
	}

	if ctx.fs.Changed("config") {
		outOpts.cfgPath = *ctx.cfgFlag
	}
	if ctx.fs.Changed("lang") {
		outOpts.lang = *ctx.langFlag
	}
	if ctx.fs.Changed("color") {
		outOpts.color = *ctx.colorFlag
	}
	if ctx.fs.Changed("config") || ctx.fs.Changed("color") {
		resolvedMode, fallbackMode, colorErr := resolveColorMode(outOpts.cfgPath, outOpts.color)
		if colorErr != nil {
			errSt := ui.ForWriter(fallbackMode, errOut)
			fmt.Fprintln(errOut, errSt.ErrorLine(outTr.T(i18n.KeyCLIErrorPrefix, outTr.T(i18n.KeyCLIUnsupportedColor, outOpts.color))))
			return ctx.fs, outOpts, outTr, resOutStyle, resErrStyle, fallbackMode, true, 2
		}
		colorMode = resolvedMode
		resOutStyle = ui.ForWriter(colorMode, out)
		resErrStyle = ui.ForWriter(colorMode, errOut)
	}
	if ctx.fs.Changed("config") || ctx.fs.Changed("lang") {
		resolved, fallbackTr, langErr := resolveTranslator(outOpts.cfgPath, outOpts.lang)
		if langErr != nil {
			fmt.Fprintln(errOut, resErrStyle.ErrorLine(fallbackTr.T(i18n.KeyCLIErrorPrefix, fallbackTr.T(i18n.KeyCLIUnsupportedLang, outOpts.lang))))
			return ctx.fs, outOpts, outTr, resOutStyle, resErrStyle, colorMode, true, 2
		}
		outTr = resolved
	}

	if *ctx.helpFlag {
		helpFS := ctx.fs
		if outTr.Locale() != tr.Locale() {
			helpFS = newSubFlagSet(name, outTr, register).fs
		}
		printSubUsage(helpFS, headerKey, outTr, errOut, resErrStyle)
		return ctx.fs, outOpts, outTr, resOutStyle, resErrStyle, colorMode, true, 0
	}

	return ctx.fs, outOpts, outTr, resOutStyle, resErrStyle, colorMode, false, 0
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

func cmdInit(opts globalOpts, args []string, in io.Reader, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var remote, machine, repoPath, branch, agyDir, cfgDir *string
	var nonInteractive, force *bool
	_, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("init", i18n.KeyInitUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		remote = fs.StringP("remote", "r", "", tr.T(i18n.KeyInitFlagRemote))
		machine = fs.StringP("machine", "m", "", tr.T(i18n.KeyInitFlagMachine))
		repoPath = fs.StringP("repo-path", "p", "", tr.T(i18n.KeyInitFlagRepoPath))
		branch = fs.StringP("branch", "b", "", tr.T(i18n.KeyInitFlagBranch))
		agyDir = fs.StringP("antigravity-dir", "a", "", tr.T(i18n.KeyInitFlagAgyDir))
		cfgDir = fs.StringP("config-dir", "d", "", tr.T(i18n.KeyInitFlagCfgDir))
		nonInteractive = fs.BoolP("non-interactive", "y", false, tr.T(i18n.KeyInitFlagNonInteractive))
		force = fs.BoolP("force", "f", false, tr.T(i18n.KeyInitFlagForce))
	})
	if done {
		return code
	}

	cfgPath := opts.cfgPath
	if cfgPath == "" {
		var err error
		cfgPath, err = config.DefaultConfigPath()
		if err != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
			return 1
		}
	}

	if _, err := os.Stat(cfgPath); err == nil && !*force {
		if *nonInteractive {
			fmt.Fprintln(errOut, errStyle.Red(tr.T(i18n.KeyInitFileExists, cfgPath)))
			return 1
		}
	}

	cfg, err := config.DefaultConfig()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	if strings.TrimSpace(opts.lang) != "" {
		if normLoc, ok := i18n.Normalize(opts.lang); ok {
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
			ans := promptLine(reader, out, tr.T(i18n.KeyInitPromptOverwrite, cfgPath), "n", outStyle)
			if !isAffirmative(ans) {
				fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyInitCancelled)))
				return 0
			}
		}

		for {
			langAns := promptLine(reader, out, tr.T(i18n.KeyInitPromptLanguage, cfg.Language), cfg.Language, outStyle)
			if normLoc, ok := i18n.Normalize(langAns); ok {
				cfg.Language = string(normLoc)
				tr = i18n.New(normLoc)
				break
			}
			fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyInitInvalidLanguage, langAns)))
		}

		cfg.MachineName = promptLine(reader, out, tr.T(i18n.KeyInitPromptMachine, cfg.MachineName), cfg.MachineName, outStyle)
		cfg.RemoteURL = promptLine(reader, out, tr.T(i18n.KeyInitPromptRemoteURL, cfg.RemoteURL), cfg.RemoteURL, outStyle)
		cfg.RepoPath = promptLine(reader, out, tr.T(i18n.KeyInitPromptRepoPath, cfg.RepoPath), cfg.RepoPath, outStyle)

		fmt.Fprintln(out)
		fmt.Fprintln(out, outStyle.BoldCyan(tr.T(i18n.KeyInitDetectedRoots)))
		printRoots(out, cfg.Roots, outStyle)
		extra := promptLine(reader, out, tr.T(i18n.KeyInitPromptAddRoot), "", outStyle)
		for strings.TrimSpace(extra) != "" {
			if k, v, ok := strings.Cut(extra, "="); ok {
				k = strings.TrimSpace(k)
				v = strings.TrimSpace(v)
				if k != "" && v != "" {
					cfg.Roots[k] = v
				}
			} else {
				fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyInitInvalidRootFormat)))
			}
			extra = promptLine(reader, out, tr.T(i18n.KeyInitPromptAnotherRoot), "", outStyle)
		}
	}

	if err := config.Save(cfgPath, cfg); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyInitErrSavingConfig, err)))
		return 1
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, outStyle.StyleBeforeColon(tr.T(i18n.KeyInitSavedConfig, outStyle.Path(cfgPath)), outStyle.BoldGreen))
	fmt.Fprintln(out, outStyle.BoldCyan(tr.T(i18n.KeyInitConfiguredRoots)))
	printRoots(out, cfg.Roots, outStyle)

	if cfg.RemoteURL != "" && !*nonInteractive {
		reader := bufio.NewReader(in)
		ans := promptLine(reader, out, tr.T(i18n.KeyInitPromptCloneRepo), "y", outStyle)
		if isAffirmative(ans) {
			sp := newCLISpinner(errOut, errStyle)
			defer sp.Stop()
			sp.Start(tr.T(i18n.KeyProgressGitPrepare))
			err := gitrepo.EnsureRepo(cfg.RepoPath, cfg.RemoteURL, cfg.Branch)
			sp.Stop()
			if err != nil {
				fmt.Fprintln(errOut, errStyle.WarnLine(tr.T(i18n.KeyInitWarnPrepareRepo, err)))
				return 1
			}
			fmt.Fprintln(out, outStyle.StyleBeforeColon(tr.T(i18n.KeyInitRepoReady, outStyle.Path(cfg.RepoPath)), outStyle.BoldGreen))
		}
	}
	return 0
}

func cmdConfig(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	fs := pflag.NewFlagSet("config", pflag.ContinueOnError)
	fs.SetInterspersed(false)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	cfgFlag := fs.StringP("config", "c", "", "")
	langFlag := fs.StringP("lang", "l", "", "")
	colorFlag := fs.String("color", "", "")
	helpFlag := fs.BoolP("help", "h", false, "")

	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		fmt.Fprintln(errOut)
		fmt.Fprintln(errOut, errStyle.FormatUsage(tr.T(i18n.KeyConfigUsageHeader)))
		return 2
	}
	if fs.Changed("config") {
		opts.cfgPath = *cfgFlag
	}
	if fs.Changed("lang") {
		opts.lang = *langFlag
	}
	if fs.Changed("color") {
		opts.color = *colorFlag
	}
	if fs.Changed("config") || fs.Changed("color") {
		resolvedMode, fallbackMode, colorErr := resolveColorMode(opts.cfgPath, opts.color)
		if colorErr != nil {
			errSt := ui.ForWriter(fallbackMode, errOut)
			fmt.Fprintln(errOut, errSt.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyCLIUnsupportedColor, opts.color))))
			return 2
		}
		outStyle = ui.ForWriter(resolvedMode, out)
		errStyle = ui.ForWriter(resolvedMode, errOut)
	}
	if fs.Changed("config") || fs.Changed("lang") {
		resolved, fallbackTr, langErr := resolveTranslator(opts.cfgPath, opts.lang)
		if langErr != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(fallbackTr.T(i18n.KeyCLIErrorPrefix, fallbackTr.T(i18n.KeyCLIUnsupportedLang, opts.lang))))
			return 2
		}
		tr = resolved
	}

	rest := fs.Args()
	if *helpFlag || len(rest) == 0 || rest[0] == "help" {
		fmt.Fprintln(out, outStyle.FormatUsage(tr.T(i18n.KeyConfigUsageHeader)))
		return 0
	}

	action := rest[0]
	actionArgs := rest[1:]
	switch action {
	case "list":
		return cmdConfigList(opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	case "get":
		return cmdConfigGet(opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	case "set":
		return cmdConfigSet(opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	case "unset":
		return cmdConfigUnset(opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	default:
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyConfigUnknownAction, action)))
		fmt.Fprintln(errOut)
		fmt.Fprintln(errOut, errStyle.FormatUsage(tr.T(i18n.KeyConfigUsageHeader)))
		return 2
	}
}

func cmdConfigList(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("config list", i18n.KeyConfigListUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, nil)
	if done {
		return code
	}
	if len(fs.Args()) != 0 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigListArgsErr))))
		return 2
	}

	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	for _, e := range config.ListEntries(cfg) {
		val := styleConfigValue(e.Key, e.Value, outStyle)
		fmt.Fprintf(out, "%s%s%s\n", outStyle.Key(e.Key), outStyle.Dim("="), val)
	}
	return 0
}

func styleConfigValue(key, val string, st *ui.Style) string {
	switch val {
	case "true":
		return st.BoldGreen(val)
	case "false":
		return st.Dim(val)
	}
	if key == "sync.max_file_size_mb" || key == "sync.keep_pre_sync_backups" {
		return st.Yellow(val)
	}
	return val
}

func cmdConfigGet(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	fs, opts, tr, _, errStyle, _, done, code := parseSubFlags("config get", i18n.KeyConfigGetUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, nil)
	if done {
		return code
	}
	pos := fs.Args()
	if len(pos) != 1 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigGetArgsErr))))
		return 2
	}

	key := strings.TrimSpace(pos[0])
	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	val, err := config.GetValue(cfg, key)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, formatConfigKeyError(err, key, tr))))
		return 1
	}
	fmt.Fprintln(out, val)
	return 0
}

func cmdConfigSet(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("config set", i18n.KeyConfigSetUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, nil)
	if done {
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
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigSetArgsErr))))
			return 2
		}
		key, val = k, v
	default:
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigSetArgsErr))))
		return 2
	}

	key = strings.TrimSpace(key)
	cfg, cfgPath, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	normVal, err := config.SetValue(cfg, key, val)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, formatConfigKeyError(err, key, tr))))
		return 1
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyInitErrSavingConfig, err)))
		return 1
	}

	if key == "language" && strings.TrimSpace(opts.lang) == "" && strings.TrimSpace(os.Getenv(config.EnvLanguage)) == "" {
		if loc, err := i18n.Resolve("", "", cfg.Language); err == nil {
			tr = i18n.New(loc)
		}
	}
	if key == "color" && strings.TrimSpace(opts.color) == "" && strings.TrimSpace(os.Getenv(config.EnvColor)) == "" {
		if mode, err := ui.ResolveMode("", "", cfg.Color); err == nil {
			outStyle = ui.ForWriter(mode, out)
		}
	}

	fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyConfigUpdated, outStyle.Key(key), outStyle.Bold(normVal), outStyle.Path(cfgPath))))
	if key == "remote_url" {
		warnIfGitOriginDiffers(out, cfg, tr, outStyle)
	}
	return 0
}

func cmdConfigUnset(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("config unset", i18n.KeyConfigUnsetUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, nil)
	if done {
		return code
	}
	pos := fs.Args()
	if len(pos) != 1 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyConfigUnsetArgsErr))))
		return 2
	}

	key := strings.TrimSpace(pos[0])
	cfg, cfgPath, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	removed, newVal, err := config.UnsetValue(cfg, key)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, formatConfigKeyError(err, key, tr))))
		return 1
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyInitErrSavingConfig, err)))
		return 1
	}

	if key == "language" && strings.TrimSpace(opts.lang) == "" && strings.TrimSpace(os.Getenv(config.EnvLanguage)) == "" {
		if loc, err := i18n.Resolve("", "", cfg.Language); err == nil {
			tr = i18n.New(loc)
		}
	}
	if key == "color" && strings.TrimSpace(opts.color) == "" && strings.TrimSpace(os.Getenv(config.EnvColor)) == "" {
		if mode, err := ui.ResolveMode("", "", cfg.Color); err == nil {
			outStyle = ui.ForWriter(mode, out)
		}
	}

	switch {
	case removed:
		fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyConfigRootRemoved, outStyle.Key(key), outStyle.Path(cfgPath))))
	case newVal == "":
		fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyConfigCleared, outStyle.Key(key), outStyle.Path(cfgPath))))
	default:
		fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyConfigResetDefault, outStyle.Key(key), outStyle.Bold(newVal), outStyle.Path(cfgPath))))
	}

	if key == "remote_url" {
		warnIfGitOriginDiffers(out, cfg, tr, outStyle)
	}
	return 0
}

func warnIfGitOriginDiffers(out io.Writer, cfg *config.Config, tr *i18n.Translator, st *ui.Style) {
	if _, err := os.Stat(filepath.Join(cfg.RepoPath, ".git")); err != nil {
		return
	}
	gitURL, err := gitrepo.RemoteURL(cfg.RepoPath, "origin")
	if err != nil || gitURL == "" || gitURL == cfg.RemoteURL {
		return
	}
	if cfg.RemoteURL == "" {
		fmt.Fprintln(out, st.WarnLine(tr.T(i18n.KeyConfigWarnRemoteStillSet, cfg.RepoPath, gitURL)))
		return
	}
	fmt.Fprintln(out, st.WarnLine(tr.T(i18n.KeyConfigWarnRemoteMismatch, cfg.RepoPath, gitURL, cfg.RepoPath, cfg.RemoteURL)))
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

func cmdStatus(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var noIgnore *bool
	_, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("status", i18n.KeyStatusUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		noIgnore = fs.BoolP("no-ignore", "I", false, tr.T(i18n.KeyStatusFlagNoIgnore))
	})
	if done {
		return code
	}

	cfg, cfgPath, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.Out = out
	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	attachSpinner(eng, sp, errOut, errStyle)
	sp.Start(tr.T(i18n.KeyProgressStatusStarting))

	rep, err := eng.StatusWithOptions(syncer.StatusOptions{NoIgnore: *noIgnore})
	sp.Stop()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyStatusMachine, outStyle.Bold(cfg.MachineName), outStyle.Dim(runtime.GOOS))))
	fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyStatusConfig, outStyle.Path(cfgPath))))
	fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyStatusRepoData, outStyle.Path(cfg.RepoPath), outStyle.Bool(rep.RepoExists))))
	if rep.RepoIgnoreExists || rep.LocalIgnoreExists {
		fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyStatusIgnoreFiles, outStyle.Bool(rep.RepoIgnoreExists), outStyle.Bool(rep.LocalIgnoreExists))))
	}
	if rep.Running != nil {
		fmt.Fprintln(out, outStyle.StatusLine(tr.T(i18n.KeyStatusAgyRunning, rep.Running.FormatReason(tr)), outStyle.BoldYellow))
	} else {
		fmt.Fprintln(out, outStyle.StatusLine(tr.T(i18n.KeyStatusAgyClosed), outStyle.BoldGreen))
	}
	fmt.Fprintln(out)
	fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyStatusSummary, rep.LocalCount, rep.RepoCount, rep.SyncedCount)))
	if rep.FilteredConvs > 0 || rep.FilteredProjects > 0 || rep.FilteredSkills > 0 || rep.FilteredFiles > 0 {
		fmt.Fprintln(out, outStyle.Dim(tr.T(i18n.KeyStatusFiltered, rep.FilteredConvs, rep.FilteredProjects, rep.FilteredSkills, rep.FilteredFiles)))
	}
	if stale := rep.StaleIgnoredTotal(); stale > 0 {
		fmt.Fprintln(out, outStyle.WarnLine(tr.T(i18n.KeyStatusStaleIgnored, stale, rep.StaleIgnoredConvs, rep.StaleIgnoredProjects, rep.StaleIgnoredCust)))
	}
	if c := rep.Customizations; c != nil {
		mcpState := outStyle.Dim(tr.T(i18n.KeyStatusDisabled))
		if c.MCPEnabled {
			mcpState = outStyle.BoldGreen(tr.T(i18n.KeyStatusEnabled))
		}
		fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyStatusCustomizations,
			len(c.LocalRules), len(c.RepoRules), len(c.LocalSkills), len(c.RepoSkills), c.PluginsCount, mcpState)))
		if c.PendingPushFiles > 0 || c.PendingPullFiles > 0 {
			fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyStatusCustPending, c.PendingPushFiles, c.PendingPullFiles)))
		}
	}
	if rep.PendingPruneConvs > 0 || rep.PendingPruneProjects > 0 || rep.PendingPruneSkills > 0 || rep.PendingPruneFiles > 0 {
		fmt.Fprintln(out, outStyle.BoldRed(tr.T(i18n.KeyStatusPendingPrunes,
			rep.PendingPruneConvs, rep.PendingPruneProjects, rep.PendingPruneSkills, rep.PendingPruneFiles)))
	}

	printBriefList(out, tr.T(i18n.KeyStatusOnlyLocal), rep.OnlyLocal, tr, outStyle, outStyle.BoldGreen)
	printBriefList(out, tr.T(i18n.KeyStatusOnlyRepo), rep.OnlyRepo, tr, outStyle, outStyle.BoldCyan)
	printBriefList(out, tr.T(i18n.KeyStatusLocalNewer), rep.LocalNewer, tr, outStyle, outStyle.BoldYellow)
	printBriefList(out, tr.T(i18n.KeyStatusRepoNewer), rep.RepoNewer, tr, outStyle, outStyle.BoldMagenta)

	if len(rep.UnmappedURIs) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, outStyle.WarnLine(tr.T(i18n.KeyStatusUnmappedURIs)))
		for _, u := range rep.UnmappedURIs {
			fmt.Fprintf(out, "  %s %s\n", outStyle.Yellow("-"), outStyle.Cyan(u))
		}
	}
	return 0
}

func cmdPush(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var only, msg *string
	var pretend, noGitPush, includeThinking, force, prune, pruneIgnored, noIgnore *bool
	_, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("push", i18n.KeyPushUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		only = fs.StringP("only", "o", "", tr.T(i18n.KeyPushFlagOnly))
		pretend = fs.BoolP("pretend", "p", false, tr.T(i18n.KeyPushFlagPretend))
		prune = fs.BoolP("prune", "P", false, tr.T(i18n.KeyPushFlagPrune))
		pruneIgnored = fs.Bool("prune-ignored", false, tr.T(i18n.KeyPushFlagPruneIgnored))
		noIgnore = fs.BoolP("no-ignore", "I", false, tr.T(i18n.KeyPushFlagNoIgnore))
		noGitPush = fs.BoolP("no-git-push", "G", false, tr.T(i18n.KeyPushFlagNoGitPush))
		includeThinking = fs.BoolP("include-thinking", "t", false, tr.T(i18n.KeyPushFlagIncThinking))
		force = fs.BoolP("force", "f", false, tr.T(i18n.KeyPushFlagForce))
		msg = fs.StringP("message", "m", "", tr.T(i18n.KeyPushFlagMessage))
	})
	if done {
		return code
	}

	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.Out = out
	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	attachSpinner(eng, sp, errOut, errStyle)
	sp.Start(tr.T(i18n.KeyProgressPushStarting))

	rep, err := eng.Push(syncer.PushOptions{
		OnlyUUID:        *only,
		Pretend:         *pretend,
		NoGitPush:       *noGitPush,
		IncludeThinking: *includeThinking,
		Force:           *force,
		Prune:           *prune,
		PruneIgnored:    *pruneIgnored,
		NoIgnore:        *noIgnore,
		CommitMessage:   *msg,
	})
	sp.Stop()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyPushErr, err)))
		if errors.Is(err, gitrepo.ErrGitCommitFailed) {
			fmt.Fprintln(errOut, errStyle.Yellow(tr.T(i18n.KeyPushGitCommitHint)))
		}
		return 1
	}

	prefix := ""
	if *pretend {
		prefix = outStyle.PretendTag() + " "
	}
	fmt.Fprintln(out, prefix+outStyle.BoldGreen(tr.T(i18n.KeyPushCompleted, "", len(rep.Exported), len(rep.SkippedUnchanged), rep.ProjectsExported)))
	if c := rep.Customizations; c != nil {
		fmt.Fprintln(out, prefix+outStyle.LabelLine(tr.T(i18n.KeyPushCustomizations,
			"", c.RulesExported, c.SkillFilesExported, outStyle.Bool(c.PluginsManifestUpdated), outStyle.Bool(c.MCPExported))))
	}
	filtSkills, filtFiles := 0, 0
	if c := rep.Customizations; c != nil {
		filtSkills = c.FilteredSkills
		filtFiles = c.FilteredFiles
	}
	if rep.FilteredConversations > 0 || rep.FilteredProjects > 0 || filtSkills > 0 || filtFiles > 0 {
		fmt.Fprintln(out, prefix+outStyle.Dim(tr.T(i18n.KeyPushFiltered,
			"", rep.FilteredConversations, rep.FilteredProjects, filtSkills, filtFiles)))
	}
	if rep.PrunedIgnoredTotal() > 0 {
		ignSkills, ignFiles := 0, 0
		if c := rep.Customizations; c != nil {
			ignSkills = len(c.PrunedIgnoredSkills)
			ignFiles = len(c.PrunedIgnoredFiles)
		}
		fmt.Fprintln(out, prefix+outStyle.BoldMagenta(tr.T(i18n.KeyPushPrunedIgnored,
			"", len(rep.PrunedIgnoredConversations), len(rep.PrunedIgnoredProjects), ignSkills, ignFiles)))
		for _, id := range rep.PrunedIgnoredConversations {
			fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldMagenta("-"), outStyle.Tag("conv", outStyle.BoldMagenta), outStyle.ID(id))
		}
		for _, id := range rep.PrunedIgnoredProjects {
			fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldMagenta("-"), outStyle.Tag("project", outStyle.BoldMagenta), outStyle.ID(id))
		}
		if c := rep.Customizations; c != nil {
			for _, s := range c.PrunedIgnoredSkills {
				fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldMagenta("-"), outStyle.Tag("skill", outStyle.BoldMagenta), outStyle.Magenta(s))
			}
			for _, f := range c.PrunedIgnoredFiles {
				fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldMagenta("-"), outStyle.Tag("file", outStyle.BoldMagenta), outStyle.Magenta(f))
			}
		}
		fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyPushPrunedIgnoredHint)))
	}
	if rep.PrunedTotal() > 0 {
		prunedSkills, prunedFiles := 0, 0
		if c := rep.Customizations; c != nil {
			prunedSkills = len(c.PrunedSkills)
			prunedFiles = len(c.PrunedFiles)
		}
		fmt.Fprintln(out, prefix+outStyle.BoldRed(tr.T(i18n.KeyPushPruned,
			"", len(rep.PrunedConversations), len(rep.PrunedProjects), prunedSkills, prunedFiles)))
		for _, id := range rep.PrunedConversations {
			fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldRed("-"), outStyle.Tag("conv", outStyle.BoldRed), outStyle.ID(id))
		}
		for _, id := range rep.PrunedProjects {
			fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldRed("-"), outStyle.Tag("project", outStyle.BoldRed), outStyle.ID(id))
		}
		if c := rep.Customizations; c != nil {
			for _, s := range c.PrunedSkills {
				fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldRed("-"), outStyle.Tag("skill", outStyle.BoldRed), outStyle.Red(s))
			}
			for _, f := range c.PrunedFiles {
				fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldRed("-"), outStyle.Tag("file", outStyle.BoldRed), outStyle.Red(f))
			}
		}
	}
	if !*pretend {
		fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyPushGitStatus, outStyle.Bool(rep.Committed), outStyle.Bool(rep.Pushed))))
	}
	if len(rep.UnmappedURIs) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, outStyle.WarnLine(tr.T(i18n.KeyPushUnmappedURIs)))
		for _, u := range rep.UnmappedURIs {
			fmt.Fprintf(out, "  %s %s\n", outStyle.Yellow("-"), outStyle.Cyan(u))
		}
	}
	return 0
}

func cmdPull(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var only *string
	var pretend, noBackup, forceOverwrite, refreshHubCache, prune, pruneIgnored, noIgnore *bool
	_, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("pull", i18n.KeyPullUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		only = fs.StringP("only", "o", "", tr.T(i18n.KeyPullFlagOnly))
		pretend = fs.BoolP("pretend", "p", false, tr.T(i18n.KeyPullFlagPretend))
		prune = fs.BoolP("prune", "P", false, tr.T(i18n.KeyPullFlagPrune))
		pruneIgnored = fs.Bool("prune-ignored", false, tr.T(i18n.KeyPullFlagPruneIgnored))
		noIgnore = fs.BoolP("no-ignore", "I", false, tr.T(i18n.KeyPullFlagNoIgnore))
		noBackup = fs.BoolP("no-backup", "B", false, tr.T(i18n.KeyPullFlagNoBackup))
		forceOverwrite = fs.BoolP("force-overwrite", "f", false, tr.T(i18n.KeyPullFlagForceOver))
		refreshHubCache = fs.BoolP("refresh-hub-cache", "r", false, tr.T(i18n.KeyPullFlagRefreshHub))
	})
	if done {
		return code
	}

	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.Out = out
	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	attachSpinner(eng, sp, errOut, errStyle)
	sp.Start(tr.T(i18n.KeyProgressPullStarting))

	rep, err := eng.Pull(syncer.PullOptions{
		OnlyUUID:        *only,
		Pretend:         *pretend,
		NoBackup:        *noBackup,
		ForceOverwrite:  *forceOverwrite,
		RefreshHubCache: *refreshHubCache,
		Prune:           *prune,
		PruneIgnored:    *pruneIgnored,
		NoIgnore:        *noIgnore,
	})
	sp.Stop()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyPullErr, err)))
		return 1
	}

	prefix := ""
	if *pretend {
		prefix = outStyle.PretendTag() + " "
	}
	if rep.BackupPath != "" {
		fmt.Fprintln(out, outStyle.StyleBeforeColon(tr.T(i18n.KeyPullBackupCreated, outStyle.Path(rep.BackupPath)), outStyle.BoldGreen))
	}
	fmt.Fprintln(out, prefix+outStyle.BoldGreen(tr.T(i18n.KeyPullSummary, "", rep.ImportedCount, rep.UpdatedCount, rep.SkippedCount)))

	custPruned, custPrunedIgn, custFilt := 0, 0, 0
	if rep.Customizations != nil {
		custPruned = rep.Customizations.PrunedCount
		custPrunedIgn = rep.Customizations.PrunedIgnoredCount
		custFilt = rep.Customizations.FilteredCount
	}
	projPruned, projPrunedIgn, projFilt := 0, 0, 0
	if rep.ProjectPlan != nil {
		projFilt = len(rep.ProjectPlan.FilteredProjects)
		projPrunedIgn = len(rep.ProjectPlan.PrunedIgnoredProjects)
		for _, p := range rep.ProjectPlan.PrunedProjects {
			if !p.SkippedLocalNewer {
				projPruned++
			}
		}
	}
	if rep.FilteredCount > 0 || projFilt > 0 || custFilt > 0 {
		fmt.Fprintln(out, prefix+outStyle.Dim(tr.T(i18n.KeyPullFiltered, "", rep.FilteredCount, projFilt, custFilt)))
	}
	if rep.PrunedCount > 0 || projPruned > 0 || custPruned > 0 {
		fmt.Fprintln(out, prefix+outStyle.BoldRed(tr.T(i18n.KeyPullPruned, "", rep.PrunedCount, projPruned, custPruned)))
	}
	if rep.PrunedIgnoredCount > 0 || projPrunedIgn > 0 || custPrunedIgn > 0 {
		fmt.Fprintln(out, prefix+outStyle.BoldRed(tr.T(i18n.KeyPullPrunedIgnored, "", rep.PrunedIgnoredCount, projPrunedIgn, custPrunedIgn)))
		if rep.ProjectPlan != nil {
			for _, p := range rep.ProjectPlan.PrunedIgnoredProjects {
				fmt.Fprintf(out, "  %s %s %s %s\n", outStyle.ActionTag("prune_ignored"), outStyle.Tag("project", outStyle.BoldRed), outStyle.Red(p.Name), outStyle.Dim("("+p.ID+")"))
			}
		}
	}

	if rep.ProjectPlan != nil {
		if len(rep.ProjectPlan.NewProjects) > 0 {
			fmt.Fprintln(out, prefix+outStyle.BoldGreen(tr.T(i18n.KeyPullNewProjects, "", len(rep.ProjectPlan.NewProjects))))
			for _, p := range rep.ProjectPlan.NewProjects {
				fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldGreen("+"), outStyle.Bold(p.Name), outStyle.Dim("("+p.ID+")"))
			}
		}
		if len(rep.ProjectPlan.Deduplicated) > 0 {
			fmt.Fprintln(out, prefix+outStyle.BoldCyan(tr.T(i18n.KeyPullDedupProjects, "", len(rep.ProjectPlan.Deduplicated))))
			for _, d := range rep.ProjectPlan.Deduplicated {
				fmt.Fprintf(out, "  %s %s: %s %s %s\n",
					outStyle.BoldCyan("~"), outStyle.Bold(d.Name), outStyle.Dim(d.RemoteID), outStyle.Dim("->"), outStyle.Cyan(d.LocalID))
			}
		}
		if len(rep.ProjectPlan.RenamedProjects) > 0 {
			fmt.Fprintln(out, prefix+outStyle.BoldCyan(tr.T(i18n.KeyPullRenamedProjects, "", len(rep.ProjectPlan.RenamedProjects))))
			for _, r := range rep.ProjectPlan.RenamedProjects {
				fmt.Fprintf(out, "  %s %s %s %s %s\n",
					outStyle.BoldCyan("~"), outStyle.Dim(r.OldName), outStyle.Dim("->"), outStyle.Bold(r.NewName), outStyle.Dim("("+r.ID+")"))
			}
		}
		if len(rep.ProjectPlan.PrunedProjects) > 0 {
			if projPruned > 0 {
				fmt.Fprintln(out, prefix+outStyle.BoldRed(tr.T(i18n.KeyPullPrunedProjects, "", projPruned)))
			}
			for _, p := range rep.ProjectPlan.PrunedProjects {
				if p.SkippedLocalNewer {
					fmt.Fprintf(out, "  %s %s %s %s %s\n",
						outStyle.ActionTag("skip_local_newer"), outStyle.Bold(p.Name), outStyle.Dim("("+p.ID+")"),
						outStyle.Dim("—"), outStyle.Yellow(tr.T(i18n.KeyProjReasonLocalNewer)))
				} else {
					fmt.Fprintf(out, "  %s %s %s\n", outStyle.BoldRed("-"), outStyle.Red(p.Name), outStyle.Dim("("+p.ID+")"))
				}
			}
		}
	}

	for _, act := range rep.Actions {
		if act.Action == syncer.PullSkipUnchanged {
			continue
		}
		styledTitle := outStyle.Bold(act.Title)
		if act.Title == "" {
			styledTitle = outStyle.Dim(tr.T(i18n.KeyCLIUntitled))
		}
		fmt.Fprintf(out, "  %s %s %s %s %s\n",
			outStyle.ActionTag(string(act.Action)), outStyle.ID(act.ConversationID),
			outStyle.Dim("—"), styledTitle, outStyle.Dim("("+act.Reason+")"))
	}

	if c := rep.Customizations; c != nil && (c.ImportedCount > 0 || c.UpdatedCount > 0 || c.PrunedCount > 0 || len(c.Actions) > 0) {
		if c.PrunedCount > 0 {
			fmt.Fprintln(out, prefix+outStyle.BoldYellow(tr.T(i18n.KeyPullCustomizationsPruned, "", c.ImportedCount, c.UpdatedCount, c.PrunedCount, c.SkippedCount)))
		} else {
			fmt.Fprintln(out, prefix+outStyle.BoldCyan(tr.T(i18n.KeyPullCustomizations, "", c.ImportedCount, c.UpdatedCount, c.SkippedCount)))
		}
		for _, act := range c.Actions {
			if act.Action == customizations.ActionSkipUnchanged {
				continue
			}
			fmt.Fprintf(out, "  %s %s %s\n",
				outStyle.CustActionTag(act.Category, string(act.Action)), outStyle.Bold(act.RelPath), outStyle.Dim("("+act.Reason+")"))
		}
	}

	if rep.HubCacheRefreshed {
		fmt.Fprintln(out, outStyle.Info(tr.T(i18n.KeyPullHubCacheRefreshed)))
	}
	if len(rep.UnmappedURIs) > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, outStyle.WarnLine(tr.T(i18n.KeyPullUnmappedURIs)))
		for _, u := range rep.UnmappedURIs {
			fmt.Fprintf(out, "  %s %s\n", outStyle.Yellow("-"), outStyle.Cyan(u))
		}
	}
	return 0
}

func cmdMergeProjects(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var listOnly, pretend, noBackup, noRepoCleanup *bool
	var newName *string
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("merge-projects", i18n.KeyMergeUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		listOnly = fs.BoolP("list", "L", false, tr.T(i18n.KeyMergeFlagList))
		newName = fs.StringP("name", "n", "", tr.T(i18n.KeyMergeFlagName))
		pretend = fs.BoolP("pretend", "p", false, tr.T(i18n.KeyMergeFlagPretend))
		noBackup = fs.BoolP("no-backup", "B", false, tr.T(i18n.KeyMergeFlagNoBackup))
		noRepoCleanup = fs.BoolP("no-repo-cleanup", "R", false, tr.T(i18n.KeyMergeFlagNoRepoCleanup))
	})
	if done {
		return code
	}

	pos := fs.Args()
	if *listOnly {
		if len(pos) != 0 {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyMergeListArgsErr))))
			fmt.Fprintln(errOut)
			printSubUsage(fs, i18n.KeyMergeUsageHeader, tr, errOut, errStyle)
			return 2
		}
	} else if len(pos) != 2 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyMergeArgsErr))))
		fmt.Fprintln(errOut)
		printSubUsage(fs, i18n.KeyMergeUsageHeader, tr, errOut, errStyle)
		return 2
	}

	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.Out = out
	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	attachSpinner(eng, sp, errOut, errStyle)

	if *listOnly {
		sp.Start(tr.T(i18n.KeyProgressScanLocal))
		items, err := eng.ListLocalProjects()
		sp.Stop()
		if err != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyMergeErr, err)))
			return 1
		}
		if len(items) == 0 {
			fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyMergeNoProjects, outStyle.Path(filepath.Join(cfg.ConfigDir, "projects")))))
			return 0
		}
		fmt.Fprintln(out, outStyle.BoldCyan(tr.T(i18n.KeyMergeProjectsHeader, len(items))))
		hasDup := false
		for _, it := range items {
			badge := "      "
			if it.DuplicateFolder {
				hasDup = true
				badge = outStyle.Tag("DUP", outStyle.BoldYellow) + " "
			}
			convs := fmt.Sprintf("%-10s", tr.T(i18n.KeyMergeConvsCount, it.ConversationCount))
			name := it.Name
			if name == "" {
				name = tr.T(i18n.KeyCLIUntitled)
			}
			fmt.Fprintf(out, "  %s%s  %s  %s\n", badge, outStyle.ID(it.ID), outStyle.Dim(convs), outStyle.Bold(name))
			for _, u := range it.FolderURIs {
				fmt.Fprintf(out, "        %s\n", outStyle.Dim(u))
			}
		}
		if hasDup {
			fmt.Fprintln(out)
			fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyMergeDupHint)))
		}
		return 0
	}

	sp.Start(tr.T(i18n.KeyProgressMergeStarting))
	rep, err := eng.MergeProjects(syncer.MergeProjectsOptions{
		Source:        pos[0],
		Target:        pos[1],
		NewName:       *newName,
		Pretend:       *pretend,
		NoBackup:      *noBackup,
		NoRepoCleanup: *noRepoCleanup,
	})
	sp.Stop()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyMergeErr, err)))
		return 1
	}

	prefix := ""
	if *pretend {
		prefix = outStyle.PretendTag() + " "
	}
	if rep.BackupPath != "" {
		fmt.Fprintln(out, outStyle.StyleBeforeColon(tr.T(i18n.KeyMergeBackupCreated, outStyle.Path(rep.BackupPath)), outStyle.BoldGreen))
	}
	fmt.Fprintln(out, prefix+outStyle.BoldGreen(tr.T(i18n.KeyMergeSummary,
		"", rep.SourceName, rep.SourceID, rep.TargetNewName, rep.TargetID, len(rep.MovedConversations))))
	for _, mc := range rep.MovedConversations {
		styledTitle := outStyle.Bold(mc.Title)
		if mc.Title == "" {
			styledTitle = outStyle.Dim(tr.T(i18n.KeyCLIUntitled))
		}
		fmt.Fprintf(out, "  %s %s %s %s\n", outStyle.BoldCyan("~"), outStyle.ID(mc.ID), outStyle.Dim("—"), styledTitle)
	}
	if rep.RenamedTarget {
		fmt.Fprintln(out, prefix+outStyle.BoldCyan(tr.T(i18n.KeyMergeRenamed, "", rep.TargetOldName, rep.TargetNewName)))
	}
	if rep.HubCacheRefreshed && !*pretend {
		fmt.Fprintln(out, outStyle.Info(tr.T(i18n.KeyMergeHubCacheRefreshed)))
	}
	if !*noRepoCleanup && (rep.RepoProjectRemoved || rep.RepoTombstoneRecorded) {
		fmt.Fprintln(out, prefix+outStyle.LabelLine(tr.T(i18n.KeyMergeRepoCleaned, "", outStyle.Bool(rep.RepoProjectRemoved), outStyle.Bool(rep.RepoTombstoneRecorded))))
	}
	if !*pretend && (rep.RepoProjectRemoved || rep.RepoTombstoneRecorded || len(rep.MovedConversations) > 0 || rep.RenamedTarget) {
		fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyMergeNextPushHint)))
	}
	return 0
}

func cmdExportMD(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var outDir, only *string
	var includeThinking, noIgnore *bool
	_, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("export-md", i18n.KeyExportUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		outDir = fs.StringP("out", "d", "./agysync-markdown-export", tr.T(i18n.KeyExportFlagOut))
		only = fs.StringP("only", "o", "", tr.T(i18n.KeyExportFlagOnly))
		includeThinking = fs.BoolP("include-thinking", "t", false, tr.T(i18n.KeyExportFlagIncThinking))
		noIgnore = fs.BoolP("no-ignore", "I", false, tr.T(i18n.KeyExportFlagNoIgnore))
	})
	if done {
		return code
	}

	var cfg *config.Config
	var err error
	if opts.cfgPath != "" {
		cfg, _, err = resolveAndLoadConfig(opts.cfgPath, tr)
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
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.Out = out
	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	attachSpinner(eng, sp, errOut, errStyle)
	sp.Start(tr.T(i18n.KeyProgressExportStarting))

	paths, err := eng.ExportMarkdownWithOptions(*outDir, *only, *includeThinking, *noIgnore)
	sp.Stop()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyExportErr, err)))
		return 1
	}
	fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyExportDone, len(paths), outStyle.Path(*outDir))))
	return 0
}

func cmdRestoreBackup(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var keepCreated *bool
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("restore-backup", i18n.KeyBackupUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		keepCreated = fs.BoolP("keep-created", "k", false, tr.T(i18n.KeyBackupFlagKeepCreated))
	})
	if done {
		return code
	}

	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	pos := fs.Args()
	if len(pos) == 0 || pos[0] == "list" {
		list, err := safety.ListBackups(cfg.BackupDir)
		if err != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyBackupErrList, err)))
			return 1
		}
		if len(list) == 0 {
			fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyBackupNoneFound, outStyle.Path(cfg.BackupDir))))
			return 0
		}
		fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyBackupAvailable, outStyle.Path(cfg.BackupDir))))
		for _, b := range list {
			item := tr.T(i18n.KeyBackupItem, outStyle.BoldGreen(b.Timestamp), b.CreatedAt.Format("2006-01-02 15:04:05 UTC"), b.FileCount)
			if strings.HasPrefix(item, "  - ") {
				item = "  " + outStyle.Green("-") + " " + item[4:]
			}
			fmt.Fprintln(out, item)
		}
		return 0
	}

	info, err := safety.CheckAntigravityRunning(cfg.AntigravityDir)
	if err == nil && info != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyBackupErrAgyRunning, info.FormatReason(tr))))
		return 1
	}

	target := pos[0]
	var backupPath string
	if target == "latest" {
		list, err := safety.ListBackups(cfg.BackupDir)
		if err != nil || len(list) == 0 {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyBackupErrNoneToRest)))
			return 1
		}
		backupPath = list[0].Path
	} else {
		backupPath = filepath.Join(cfg.BackupDir, target)
	}

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	sp.Start(tr.T(i18n.KeyProgressRestoringBackup))
	restoreErr := safety.RestoreBackup(backupPath, !*keepCreated)
	sp.Stop()
	if restoreErr != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyBackupErrRestore, backupPath, restoreErr)))
		return 1
	}
	fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyBackupRestored, outStyle.Path(backupPath))))
	return 0
}

func cmdDoctor(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style, colorMode ui.Mode) int {
	_, opts, tr, outStyle, errStyle, colorMode, done, code := parseSubFlags("doctor", i18n.KeyDoctorUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, nil)
	if done {
		return code
	}

	hasError := false
	okf := func(key i18n.Key, a ...any) {
		fmt.Fprintln(out, outStyle.Badge(tr.T(i18n.KeyDoctorTagOK), outStyle.BoldGreen)+tr.T(key, a...))
	}
	warnf := func(key i18n.Key, a ...any) {
		fmt.Fprintln(out, outStyle.Badge(tr.T(i18n.KeyDoctorTagWarn), outStyle.BoldYellow)+outStyle.Yellow(tr.T(key, a...)))
	}
	errf := func(key i18n.Key, a ...any) {
		hasError = true
		fmt.Fprintln(out, outStyle.Badge(tr.T(i18n.KeyDoctorTagError), outStyle.BoldRed)+outStyle.Red(tr.T(key, a...)))
	}

	if gitVer, err := gitrepo.CheckGitInstalled(); err != nil {
		errf(i18n.KeyDoctorGitErr, err)
	} else {
		okf(i18n.KeyDoctorGitOK, gitVer)
	}

	cfg, cfgPath, err := resolveAndLoadConfig(opts.cfgPath, tr)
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
	if strings.TrimSpace(cfg.Color) != "" {
		if _, ok := ui.NormalizeMode(cfg.Color); !ok {
			warnf(i18n.KeyDoctorColorInvalid, cfg.Color, colorMode)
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

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()

	sumDB := filepath.Join(cfg.AntigravityDir, "conversation_summaries.db")
	if _, err := os.Stat(sumDB); err == nil {
		sp.Start(tr.T(i18n.KeyProgressCheckingSummaries))
		integrityErr := store.CheckIntegrity(sumDB)
		if integrityErr != nil {
			sp.Stop()
			errf(i18n.KeyDoctorSumDBErr, integrityErr)
		} else {
			sums, readErr := store.ReadAllSummaries(sumDB)
			sp.Stop()
			if readErr != nil {
				errf(i18n.KeyDoctorSumDBReadErr, readErr)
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
		var dbFiles []string
		for _, ent := range entries {
			if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".db") {
				dbFiles = append(dbFiles, ent.Name())
			}
		}
		totalDB := len(dbFiles)
		badDB := 0
		if totalDB > 0 {
			sp.Start(tr.T(i18n.KeyProgressCheckingConvDBs))
		}
		for i, name := range dbFiles {
			sp.UpdateProgress(tr.T(i18n.KeyProgressCheckingConvDBs), i+1, totalDB)
			if err := store.CheckIntegrity(filepath.Join(convsDir, name)); err != nil {
				badDB++
				sp.RunPaused(func() {
					errf(i18n.KeyDoctorConvDBCorrupt, name, err)
				})
			}
		}
		sp.Stop()
		if badDB == 0 {
			okf(i18n.KeyDoctorConvDBOK, totalDB, totalDB)
		}
	}

	// Check global customizations (rules, skills, plugins inventory, mcp_config opt-in).
	sp.Start(tr.T(i18n.KeyProgressStatusCustomizations))
	custSt, custErr := customizations.Status(customizations.Options{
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
	})
	sp.Stop()
	if custErr == nil {
		mcpMode := tr.T(i18n.KeyStatusDisabled)
		if cfg.Sync.MCPConfigEnabled() {
			mcpMode = tr.T(i18n.KeyStatusEnabled)
		}
		okf(i18n.KeyDoctorCustOK,
			custSt.LocalRules, len(custSt.LocalSkills), strings.Join(custSt.LocalSkills, ", "), custSt.PluginsCount, mcpMode)
	}

	// Validate shared and optional local .agysyncignore files.
	repoIgnorePath := filepath.Join(cfg.RepoPath, ignore.FileName)
	localIgnorePath := config.LocalIgnorePath(cfg)
	env := ignore.NewEnv(runtime.GOOS, cfg.MachineName, cfg.Tags)
	for _, ig := range []struct {
		scope string
		path  string
	}{
		{"repo", repoIgnorePath},
		{"local", localIgnorePath},
	} {
		if ig.path == "" {
			continue
		}
		if _, stErr := os.Stat(ig.path); stErr != nil {
			if os.IsNotExist(stErr) {
				okf(i18n.KeyDoctorIgnoreMissing, ig.scope, ig.path)
			}
			continue
		}
		var m *ignore.Matcher
		var igErr error
		if ig.scope == "repo" {
			m, igErr = ignore.LoadFiles(ig.path, "", env)
		} else {
			m, igErr = ignore.LoadFiles("", ig.path, env)
		}
		if igErr != nil {
			errf(i18n.KeyDoctorIgnoreErr, ig.scope, igErr)
		} else {
			okf(i18n.KeyDoctorIgnoreOK, ig.scope, ig.path, m.RuleCount())
		}
	}

	// Check repo remote connectivity if initialized.
	if _, err := os.Stat(filepath.Join(cfg.RepoPath, ".git")); err == nil {
		if gitrepo.HasRemote(cfg.RepoPath, "origin") {
			sp.Start(tr.T(i18n.KeyProgressCheckingRemote))
			remoteErr := gitrepo.CheckRemoteAccess(cfg.RepoPath)
			sp.Stop()
			if remoteErr != nil {
				warnf(i18n.KeyDoctorRemoteErr, cfg.RemoteURL, remoteErr)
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

func cmdIgnore(opts globalOpts, args []string, in io.Reader, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	fs := pflag.NewFlagSet("ignore", pflag.ContinueOnError)
	fs.SetInterspersed(false)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	cfgFlag := fs.StringP("config", "c", "", "")
	langFlag := fs.StringP("lang", "l", "", "")
	colorFlag := fs.String("color", "", "")
	helpFlag := fs.BoolP("help", "h", false, "")

	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		fmt.Fprintln(errOut)
		fmt.Fprintln(errOut, errStyle.FormatUsage(tr.T(i18n.KeyIgnoreUsageHeader)))
		return 2
	}
	if fs.Changed("config") {
		opts.cfgPath = *cfgFlag
	}
	if fs.Changed("lang") {
		opts.lang = *langFlag
	}
	if fs.Changed("color") {
		opts.color = *colorFlag
	}
	if fs.Changed("config") || fs.Changed("color") {
		resolvedMode, fallbackMode, colorErr := resolveColorMode(opts.cfgPath, opts.color)
		if colorErr != nil {
			errSt := ui.ForWriter(fallbackMode, errOut)
			fmt.Fprintln(errOut, errSt.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyCLIUnsupportedColor, opts.color))))
			return 2
		}
		outStyle = ui.ForWriter(resolvedMode, out)
		errStyle = ui.ForWriter(resolvedMode, errOut)
	}
	if fs.Changed("config") || fs.Changed("lang") {
		resolved, fallbackTr, langErr := resolveTranslator(opts.cfgPath, opts.lang)
		if langErr != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(fallbackTr.T(i18n.KeyCLIErrorPrefix, fallbackTr.T(i18n.KeyCLIUnsupportedLang, opts.lang))))
			return 2
		}
		tr = resolved
	}

	rest := fs.Args()
	if *helpFlag || len(rest) == 0 || rest[0] == "help" {
		fmt.Fprintln(out, outStyle.FormatUsage(tr.T(i18n.KeyIgnoreUsageHeader)))
		return 0
	}

	action := rest[0]
	actionArgs := rest[1:]
	switch action {
	case "init":
		return cmdIgnoreInit(opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	case "path":
		return cmdIgnorePath(opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	case "show":
		return cmdIgnoreShow(opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	case "check":
		return cmdIgnoreCheck(opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	case "edit":
		return cmdIgnoreEdit(opts, actionArgs, in, out, errOut, tr, outStyle, errStyle)
	default:
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyIgnoreUnknownAction, action)))
		fmt.Fprintln(errOut)
		fmt.Fprintln(errOut, errStyle.FormatUsage(tr.T(i18n.KeyIgnoreUsageHeader)))
		return 2
	}
}

func resolveIgnoreTargetPath(cfg *config.Config, local bool) string {
	if local {
		return config.LocalIgnorePath(cfg)
	}
	return filepath.Join(cfg.RepoPath, ignore.FileName)
}

func cmdIgnoreInit(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var local, force *bool
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("ignore init", i18n.KeyIgnoreInitUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		local = fs.BoolP("local", "L", false, tr.T(i18n.KeyIgnoreFlagLocal))
		force = fs.BoolP("force", "f", false, tr.T(i18n.KeyIgnoreFlagForce))
	})
	if done {
		return code
	}
	if len(fs.Args()) != 0 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyIgnoreArgsErr, "init"))))
		return 2
	}
	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	target := resolveIgnoreTargetPath(cfg, *local)
	if _, err := os.Stat(target); err == nil && !*force {
		fmt.Fprintln(errOut, errStyle.Red(tr.T(i18n.KeyIgnoreFileExists, target)))
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	tmpl := ignore.Template(string(tr.Locale()), *local)
	if err := os.WriteFile(target, []byte(tmpl), 0o644); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	fmt.Fprintln(out, outStyle.StyleBeforeColon(tr.T(i18n.KeyIgnoreCreated, outStyle.Path(target)), outStyle.BoldGreen))
	return 0
}

func cmdIgnorePath(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var local *bool
	fs, opts, tr, _, errStyle, _, done, code := parseSubFlags("ignore path", i18n.KeyIgnorePathUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		local = fs.BoolP("local", "L", false, tr.T(i18n.KeyIgnoreFlagLocal))
	})
	if done {
		return code
	}
	if len(fs.Args()) != 0 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyIgnoreArgsErr, "path"))))
		return 2
	}
	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	fmt.Fprintln(out, resolveIgnoreTargetPath(cfg, *local))
	return 0
}

func cmdIgnoreShow(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var local *bool
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("ignore show", i18n.KeyIgnoreShowUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		local = fs.BoolP("local", "L", false, tr.T(i18n.KeyIgnoreFlagLocal))
	})
	if done {
		return code
	}
	if len(fs.Args()) != 0 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyIgnoreArgsErr, "show"))))
		return 2
	}
	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	env := ignore.NewEnv(runtime.GOOS, cfg.MachineName, cfg.Tags)
	fams := strings.Join(env.Families(), ",")
	if fams == "" {
		fams = "-"
	}
	tagsStr := strings.Join(env.Tags, ",")
	if tagsStr == "" {
		tagsStr = "-"
	}
	fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyIgnoreEnvHeader, outStyle.Bold(env.OS), outStyle.Cyan(fams), outStyle.Bold(env.Machine), outStyle.Cyan(tagsStr))))

	repoPath := filepath.Join(cfg.RepoPath, ignore.FileName)
	localPath := config.LocalIgnorePath(cfg)
	if *local {
		repoPath = ""
	}
	m, err := ignore.LoadFiles(repoPath, localPath, env)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	if *local && !m.LocalExists {
		fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyIgnoreNotFound, localPath, " --local")))
		return 0
	}
	if !m.RepoExists && !m.LocalExists {
		fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyIgnoreNotFound, filepath.Join(cfg.RepoPath, ignore.FileName), "")))
		return 0
	}
	if len(m.Rules) == 0 {
		fmt.Fprintln(out, outStyle.Dim(tr.T(i18n.KeyIgnoreNoRules)))
		return 0
	}

	lastSource := ""
	counts := map[string]int{}
	for _, r := range m.Rules {
		counts[r.Source]++
	}
	for _, r := range m.Rules {
		if r.Source != lastSource {
			lastSource = r.Source
			fmt.Fprintln(out)
			fmt.Fprintln(out, outStyle.BoldCyan(tr.T(i18n.KeyIgnoreFileHeader, r.Source, counts[r.Source])))
		}
		secLabel := "[" + string(r.Section)
		if r.ExprRaw != "" {
			secLabel += ":" + r.ExprRaw
		}
		secLabel += "]"
		fmt.Fprintf(out, "  %s  %s  %s\n", outStyle.Dim(fmt.Sprintf("%4d", r.Line)), outStyle.Tag(secLabel[1:len(secLabel)-1], outStyle.BoldYellow), r.Raw)
	}
	return 0
}

func cmdIgnoreCheck(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var osFlag, machineFlag *string
	var tagFlags *[]string
	var showAll *bool
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("ignore check", i18n.KeyIgnoreCheckUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		osFlag = fs.StringP("os", "s", "", tr.T(i18n.KeyIgnoreFlagOS))
		machineFlag = fs.StringP("machine", "m", "", tr.T(i18n.KeyIgnoreFlagMachine))
		tagFlags = fs.StringSliceP("tag", "t", nil, tr.T(i18n.KeyIgnoreFlagTag))
		showAll = fs.BoolP("all", "a", false, tr.T(i18n.KeyIgnoreFlagAll))
	})
	if done {
		return code
	}
	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	env := ignore.NewEnv(runtime.GOOS, cfg.MachineName, cfg.Tags)
	if strings.TrimSpace(*osFlag) != "" {
		normOS, ok := ignore.NormalizeOS(*osFlag)
		if !ok {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyIgnoreInvalidOS, *osFlag))))
			return 2
		}
		env.OS = normOS
	}
	if strings.TrimSpace(*machineFlag) != "" {
		env.Machine = strings.TrimSpace(*machineFlag)
	}
	if fs.Changed("tag") {
		env = ignore.NewEnv(env.OS, env.Machine, *tagFlags)
	}

	eng := syncer.NewEngine(cfg)
	eng.Translator = tr
	eng.EnvOverride = &env

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	attachSpinner(eng, sp, errOut, errStyle)
	sp.Start(tr.T(i18n.KeyProgressScanLocal))

	rep, err := eng.CheckIgnore(syncer.CheckIgnoreOptions{
		EnvOverride: &env,
		IncludeAll:  *showAll,
		Filters:     fs.Args(),
	})
	sp.Stop()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	tagsStr := strings.Join(rep.Env.Tags, ",")
	if tagsStr == "" {
		tagsStr = "-"
	}
	fmt.Fprintln(out, outStyle.BoldCyan(tr.T(i18n.KeyIgnoreCheckHeader, rep.RuleCount, rep.Env.OS, rep.Env.Machine, tagsStr)))
	if len(rep.Items) == 0 {
		fmt.Fprintln(out, outStyle.Dim(tr.T(i18n.KeyIgnoreCheckNoMatches)))
	}
	for _, it := range rep.Items {
		name := it.Name
		if name == "" {
			name = tr.T(i18n.KeyCLIUntitled)
		}
		line := fmt.Sprintf("  %s %s %s",
			outStyle.ActionTag(string(it.Action)),
			outStyle.Tag(it.Kind, outStyle.Cyan),
			outStyle.Bold(name))
		if it.ID != "" && it.ID != it.Name {
			line += " " + outStyle.Dim("("+it.ID+")")
		}
		if it.Action == ignore.ActionIgnore && it.InRepo {
			line += " " + outStyle.Tag(strings.Trim(tr.T(i18n.KeyIgnoreInRepoTag), "[]"), outStyle.BoldRed)
		}
		if it.Rule != nil {
			detail := fmt.Sprintf("%s:%d %s", filepath.Base(it.Rule.Source), it.Rule.Line, it.Rule.Raw)
			if it.InheritedFrom != "" {
				detail += " — " + tr.T(i18n.KeyIgnoreInheritedFrom, it.InheritedFrom)
			}
			line += " " + outStyle.Dim("["+detail+"]")
		}
		fmt.Fprintln(out, line)
	}
	if rep.StaleIgnoredInRepo > 0 {
		fmt.Fprintln(out)
		fmt.Fprintln(out, outStyle.WarnLine(tr.T(i18n.KeyIgnoreCheckStaleHint, rep.StaleIgnoredInRepo)))
	}
	return 0
}

func cmdIgnoreEdit(opts globalOpts, args []string, in io.Reader, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var local *bool
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("ignore edit", i18n.KeyIgnoreEditUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		local = fs.BoolP("local", "L", false, tr.T(i18n.KeyIgnoreFlagLocal))
	})
	if done {
		return code
	}
	if len(fs.Args()) != 0 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyIgnoreArgsErr, "edit"))))
		return 2
	}
	cfg, _, err := resolveAndLoadConfig(opts.cfgPath, tr)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	target := resolveIgnoreTargetPath(cfg, *local)
	if _, err := os.Stat(target); os.IsNotExist(err) {
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
			return 1
		}
		if err := os.WriteFile(target, []byte(ignore.Template(string(tr.Locale()), *local)), 0o644); err != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
			return 1
		}
	}

	editor := strings.TrimSpace(os.Getenv("VISUAL"))
	if editor == "" {
		editor = strings.TrimSpace(os.Getenv("EDITOR"))
	}
	if editor == "" {
		if runtime.GOOS == "windows" {
			editor = "notepad"
		} else {
			editor = "vi"
		}
	}
	parts := strings.Fields(editor)
	cmd := exec.Command(parts[0], append(parts[1:], target)...)
	cmd.Stdin = in
	cmd.Stdout = out
	cmd.Stderr = errOut
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyIgnoreEditErr, editor, err)))
		return 1
	}

	env := ignore.NewEnv(runtime.GOOS, cfg.MachineName, cfg.Tags)
	var m *ignore.Matcher
	if *local {
		m, err = ignore.LoadFiles("", target, env)
	} else {
		m, err = ignore.LoadFiles(target, "", env)
	}
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyIgnoreEditInvalid, err)))
		return 1
	}
	fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyIgnoreEditValidated, outStyle.Path(target), m.RuleCount())))
	return 0
}

func cmdMan(opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, errStyle *ui.Style) int {
	fs, _, tr, _, errStyle, _, done, code := parseSubFlags("man", i18n.KeyManUsageHeader, opts, args, tr, out, errOut, ui.New(false), errStyle, nil)
	if done {
		return code
	}
	if len(fs.Args()) != 0 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyManArgsErr))))
		return 2
	}
	fmt.Fprint(out, manpages.ForLocale(string(tr.Locale())))
	return 0
}

func newCLISpinner(errOut io.Writer, errStyle *ui.Style) *ui.Spinner {
	return ui.NewSpinner(ui.SpinnerOptions{
		Writer:  errOut,
		Style:   errStyle,
		Enabled: ui.ShouldSpin(errOut),
	})
}

func attachSpinner(eng *syncer.Engine, sp *ui.Spinner, errOut io.Writer, errStyle *ui.Style) {
	eng.Err = errStyle.WrapWarnWriter(sp.WrapWriter(errOut))
	eng.OnProgress = func(ev syncer.ProgressEvent) {
		sp.UpdateProgress(ev.Message, ev.Current, ev.Total)
	}
}

func promptLine(r *bufio.Reader, out io.Writer, label, fallback string, st *ui.Style) string {
	fmt.Fprintf(out, "%s: ", st.Prompt(label))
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

func printRoots(w io.Writer, roots map[string]string, st *ui.Style) {
	keys := make([]string, 0, len(roots))
	for k := range roots {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		padded := fmt.Sprintf("%-14s", k)
		fmt.Fprintf(w, "  %s %s %s %s\n", st.Green("-"), st.Cyan(padded), st.Dim("=>"), st.Path(roots[k]))
	}
}

func printBriefList(w io.Writer, heading string, items []syncer.ConvBrief, tr *i18n.Translator, st *ui.Style, headingFn func(string) string) {
	if len(items) == 0 {
		return
	}
	if headingFn == nil {
		headingFn = st.BoldCyan
	}
	fmt.Fprintf(w, "\n%s\n", headingFn(fmt.Sprintf("%s (%d):", heading, len(items))))
	for _, it := range items {
		styledTitle := st.Bold(it.Title)
		if it.Title == "" {
			styledTitle = st.Dim(tr.T(i18n.KeyCLIUntitled))
		}
		fmt.Fprintf(w, "  %s %s  %s %s\n",
			headingFn("-"), st.Cyan(it.ID), styledTitle, st.Dim("("+tr.T(i18n.KeyStatusSteps, it.StepCount)+")"))
	}
}
