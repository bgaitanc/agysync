package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"

	"github.com/spf13/pflag"

	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ui"
)

var version = "dev"

type globalOpts struct {
	cfgPath string
	lang    string
	color   string
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(runWithContext(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func newAppService(opts globalOpts, tr *i18n.Translator) *app.Service {
	return app.NewService(app.Options{
		ConfigPath: opts.cfgPath,
		Translator: tr,
	})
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
	return runWithContext(context.Background(), args, in, out, errOut)
}

func normalizeHelpArgs(goos string, args []string) []string {
	if goos != "windows" {
		return args
	}
	var out []string
	for i, a := range args {
		if a == "--" {
			if out != nil {
				out = append(out, args[i:]...)
			}
			break
		}
		if a == "/?" {
			if out == nil {
				out = make([]string, 0, len(args))
				out = append(out, args[:i]...)
			}
			out = append(out, "--help")
			continue
		}
		if out != nil {
			out = append(out, a)
		}
	}
	if out == nil {
		return args
	}
	return out
}

func runWithContext(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) int {
	args = normalizeHelpArgs(runtime.GOOS, args)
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
		return cmdInit(ctx, opts, subArgs, in, out, errOut, tr, outStyle, errStyle)
	case "config":
		return cmdConfig(ctx, opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "ignore":
		return cmdIgnore(ctx, opts, subArgs, in, out, errOut, tr, outStyle, errStyle)
	case "status":
		return cmdStatus(ctx, opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "push":
		return cmdPush(ctx, opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "pull":
		return cmdPull(ctx, opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "merge-projects":
		return cmdMergeProjects(ctx, opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "export-md":
		return cmdExportMD(ctx, opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "restore-backup":
		return cmdRestoreBackup(ctx, opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "doctor":
		return cmdDoctor(ctx, opts, subArgs, out, errOut, tr, outStyle, errStyle, colorMode)
	case "ui":
		return cmdUI(ctx, opts, subArgs, out, errOut, tr, outStyle, errStyle)
	case "man":
		return cmdMan(opts, subArgs, in, out, errOut, tr, outStyle, errStyle)
	default:
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIUnknownSubcommand, sub)))
		fmt.Fprintln(errOut)
		printUsage(errOut, tr, errStyle)
		return 2
	}
}
