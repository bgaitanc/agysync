package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"

	"github.com/spf13/pflag"

	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/syncer"
	"github.com/bgaitanc/agysync/internal/ui"
)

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

func newCLISpinner(errOut io.Writer, errStyle *ui.Style) *ui.Spinner {
	return ui.NewSpinner(ui.SpinnerOptions{
		Writer:  errOut,
		Style:   errStyle,
		Enabled: ui.ShouldSpin(errOut),
	})
}

func cliHooks(out, errOut io.Writer, errStyle *ui.Style, sp *ui.Spinner) app.Hooks {
	return app.Hooks{
		Out: out,
		Err: errStyle.WrapWarnWriter(sp.WrapWriter(errOut)),
		OnProgress: func(ev syncer.ProgressEvent) {
			sp.UpdateProgress(ev.Message, ev.Current, ev.Total)
		},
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
