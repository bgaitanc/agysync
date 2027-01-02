package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/pflag"

	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ui"
)

func cmdConfig(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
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
		return cmdConfigSet(ctx, opts, actionArgs, out, errOut, tr, outStyle, errStyle)
	case "unset":
		return cmdConfigUnset(ctx, opts, actionArgs, out, errOut, tr, outStyle, errStyle)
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

	entries, _, err := newAppService(opts, tr).ListConfig()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	for _, e := range entries {
		val := styleConfigValue(e.Key, e.Value, outStyle)
		fmt.Fprintf(out, "%s%s%s\n", outStyle.Key(e.Key), outStyle.Dim("="), val)
	}
	return 0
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
	val, err := newAppService(opts, tr).GetConfig(key)
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, formatConfigKeyError(err, key, tr))))
		return 1
	}
	fmt.Fprintln(out, val)
	return 0
}

func cmdConfigSet(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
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
	res, err := newAppService(opts, tr).SetConfig(ctx, key, val)
	if err != nil {
		if strings.Contains(err.Error(), "write config") || strings.Contains(err.Error(), "create config directory") || strings.Contains(err.Error(), "marshal config") {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyInitErrSavingConfig, err)))
			return 1
		}
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, formatConfigKeyError(err, key, tr))))
		return 1
	}

	if key == "language" && strings.TrimSpace(opts.lang) == "" && strings.TrimSpace(os.Getenv(config.EnvLanguage)) == "" {
		if loc, err := i18n.Resolve("", "", res.Config.Language); err == nil {
			tr = i18n.New(loc)
		}
	}
	if key == "color" && strings.TrimSpace(opts.color) == "" && strings.TrimSpace(os.Getenv(config.EnvColor)) == "" {
		if mode, err := ui.ResolveMode("", "", res.Config.Color); err == nil {
			outStyle = ui.ForWriter(mode, out)
		}
	}

	fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyConfigUpdated, outStyle.Key(key), outStyle.Bold(res.Value), outStyle.Path(res.ConfigPath))))
	printRemoteMismatchWarning(out, res.RemoteMismatch, tr, outStyle)
	return 0
}

func cmdConfigUnset(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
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
	res, err := newAppService(opts, tr).UnsetConfig(ctx, key)
	if err != nil {
		if strings.Contains(err.Error(), "write config") || strings.Contains(err.Error(), "create config directory") || strings.Contains(err.Error(), "marshal config") {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyInitErrSavingConfig, err)))
			return 1
		}
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, formatConfigKeyError(err, key, tr))))
		return 1
	}

	if key == "language" && strings.TrimSpace(opts.lang) == "" && strings.TrimSpace(os.Getenv(config.EnvLanguage)) == "" {
		if loc, err := i18n.Resolve("", "", res.Config.Language); err == nil {
			tr = i18n.New(loc)
		}
	}
	if key == "color" && strings.TrimSpace(opts.color) == "" && strings.TrimSpace(os.Getenv(config.EnvColor)) == "" {
		if mode, err := ui.ResolveMode("", "", res.Config.Color); err == nil {
			outStyle = ui.ForWriter(mode, out)
		}
	}

	switch {
	case res.Removed:
		fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyConfigRootRemoved, outStyle.Key(key), outStyle.Path(res.ConfigPath))))
	case res.Value == "":
		fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyConfigCleared, outStyle.Key(key), outStyle.Path(res.ConfigPath))))
	default:
		fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyConfigResetDefault, outStyle.Key(key), outStyle.Bold(res.Value), outStyle.Path(res.ConfigPath))))
	}

	printRemoteMismatchWarning(out, res.RemoteMismatch, tr, outStyle)
	return 0
}

func printRemoteMismatchWarning(out io.Writer, mm *app.RemoteMismatchInfo, tr *i18n.Translator, st *ui.Style) {
	if mm == nil {
		return
	}
	if mm.ConfigEmpty {
		fmt.Fprintln(out, st.WarnLine(tr.T(i18n.KeyConfigWarnRemoteStillSet, mm.RepoPath, mm.GitURL)))
		return
	}
	fmt.Fprintln(out, st.WarnLine(tr.T(i18n.KeyConfigWarnRemoteMismatch, mm.RepoPath, mm.GitURL, mm.RepoPath, mm.ConfigURL)))
}
