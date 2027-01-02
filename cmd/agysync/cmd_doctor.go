package main

import (
	"context"
	"fmt"
	"io"

	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/doctor"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/syncer"
	"github.com/bgaitanc/agysync/internal/ui"
)

func cmdDoctor(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style, colorMode ui.Mode) int {
	_, opts, tr, outStyle, errStyle, colorMode, done, code := parseSubFlags("doctor", i18n.KeyDoctorUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, nil)
	if done {
		return code
	}

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()

	printItem := func(it doctor.CheckItem) {
		switch it.Severity {
		case doctor.SeverityOK:
			fmt.Fprintln(out, outStyle.Badge(tr.T(i18n.KeyDoctorTagOK), outStyle.BoldGreen)+it.Message)
		case doctor.SeverityWarn:
			fmt.Fprintln(out, outStyle.Badge(tr.T(i18n.KeyDoctorTagWarn), outStyle.BoldYellow)+outStyle.Yellow(it.Message))
		case doctor.SeverityError:
			fmt.Fprintln(out, outStyle.Badge(tr.T(i18n.KeyDoctorTagError), outStyle.BoldRed)+outStyle.Red(it.Message))
		}
	}

	svc := newAppService(opts, tr)
	rep := svc.Doctor(ctx, app.DoctorOptions{
		ResolvedColor: string(colorMode),
		OnItem: func(it doctor.CheckItem) {
			if it.ID == "conv_db" && it.Severity == doctor.SeverityError {
				sp.RunPaused(func() {
					printItem(it)
				})
				return
			}
			sp.Stop()
			printItem(it)
		},
	}, app.Hooks{
		OnProgress: func(ev syncer.ProgressEvent) {
			if ev.Total > 0 {
				sp.UpdateProgress(ev.Message, ev.Current, ev.Total)
			} else {
				sp.Start(ev.Message)
			}
		},
	})
	sp.Stop()

	if rep.HasErrors {
		return 1
	}
	return 0
}
