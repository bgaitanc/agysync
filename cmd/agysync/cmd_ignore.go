package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/pflag"

	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/syncer"
	"github.com/bgaitanc/agysync/internal/ui"
)

func cmdIgnore(ctx context.Context, opts globalOpts, args []string, in io.Reader, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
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
		return cmdIgnoreCheck(ctx, opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	case "edit":
		return cmdIgnoreEdit(opts, actionArgs, in, out, errOut, tr, outStyle, errStyle)
	default:
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyIgnoreUnknownAction, action)))
		fmt.Fprintln(errOut)
		fmt.Fprintln(errOut, errStyle.FormatUsage(tr.T(i18n.KeyIgnoreUsageHeader)))
		return 2
	}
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
	target, err := newAppService(opts, tr).IgnoreInit(*local, *force, string(tr.Locale()))
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			fmt.Fprintln(errOut, errStyle.Red(tr.T(i18n.KeyIgnoreFileExists, target)))
			return 1
		}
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
	target, err := newAppService(opts, tr).IgnorePath(*local)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	fmt.Fprintln(out, target)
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

	res, err := newAppService(opts, tr).IgnoreShow(*local)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	fams := strings.Join(res.Env.Families(), ",")
	if fams == "" {
		fams = "-"
	}
	tagsStr := strings.Join(res.Env.Tags, ",")
	if tagsStr == "" {
		tagsStr = "-"
	}
	fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyIgnoreEnvHeader, outStyle.Bold(res.Env.OS), outStyle.Cyan(fams), outStyle.Bold(res.Env.Machine), outStyle.Cyan(tagsStr))))

	if *local && !res.LocalExists {
		fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyIgnoreNotFound, res.LocalPath, " --local")))
		return 0
	}
	if !res.RepoExists && !res.LocalExists {
		fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyIgnoreNotFound, res.RepoPath, "")))
		return 0
	}
	if len(res.Rules) == 0 {
		fmt.Fprintln(out, outStyle.Dim(tr.T(i18n.KeyIgnoreNoRules)))
		return 0
	}

	lastSource := ""
	counts := map[string]int{}
	for _, r := range res.Rules {
		counts[r.Source]++
	}
	for _, r := range res.Rules {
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

func cmdIgnoreCheck(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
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

	svc := newAppService(opts, tr)
	cfg, _, err := svc.LoadConfig()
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

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	sp.Start(tr.T(i18n.KeyProgressScanLocal))

	rep, err := svc.IgnoreCheck(ctx, syncer.CheckIgnoreOptions{
		EnvOverride: &env,
		IncludeAll:  *showAll,
		Filters:     fs.Args(),
	}, cliHooks(out, errOut, errStyle, sp))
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

	svc := newAppService(opts, tr)
	target, err := svc.IgnorePath(*local)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	if _, err := os.Stat(target); os.IsNotExist(err) {
		if _, initErr := svc.IgnoreInit(*local, false, string(tr.Locale())); initErr != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, initErr)))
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

	cfg, _, err := svc.LoadConfig()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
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
