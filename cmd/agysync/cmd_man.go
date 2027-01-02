package main

import (
	"fmt"
	"io"

	manpages "github.com/bgaitanc/agysync/docs/man"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ui"
)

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
