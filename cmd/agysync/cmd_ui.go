package main

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/pflag"

	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ui"
	"github.com/bgaitanc/agysync/internal/webui"
)

func cmdUI(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var port *int
	var noOpen *bool
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("ui", i18n.KeyUIUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		port = fs.Int("port", 0, tr.T(i18n.KeyUIFlagPort))
		noOpen = fs.BoolP("no-open", "n", false, tr.T(i18n.KeyUIFlagNoOpen))
	})
	if done {
		return code
	}
	if len(fs.Args()) != 0 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyUIArgsErr))))
		fmt.Fprintln(errOut)
		printSubUsage(fs, i18n.KeyUIUsageHeader, tr, errOut, errStyle)
		return 2
	}
	if *port < 0 || *port > 65535 {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, tr.T(i18n.KeyUIInvalidPort, *port))))
		return 2
	}

	svc := app.NewService(app.Options{
		ConfigPath:        opts.cfgPath,
		Translator:        tr,
		NonInteractiveGit: true,
	})
	srv, err := webui.NewServer(webui.Options{
		Service:    svc,
		Version:    effectiveVersion(),
		Locale:     string(tr.Locale()),
		LangPinned: opts.lang != "",
		Port:       *port,
		NoOpen:     *noOpen,
		OpenBrowserFn: func(url string) error {
			bErr := webui.OpenBrowser(url)
			if bErr != nil {
				fmt.Fprintln(errOut, errStyle.WarnLine(tr.T(i18n.KeyUIOpenBrowserWarn, bErr)))
			}
			return bErr
		},
		Out: out,
		Err: errOut,
	})
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	err = srv.Serve(ctx, func(authURL string) {
		fmt.Fprintln(out, outStyle.StyleBeforeColon(tr.T(i18n.KeyUIListening, outStyle.Cyan(authURL)), outStyle.BoldGreen))
	})
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}
	fmt.Fprintln(out, outStyle.Dim(tr.T(i18n.KeyUIShuttingDown)))
	return 0
}
