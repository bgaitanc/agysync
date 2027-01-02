package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/spf13/pflag"

	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/syncer"
	"github.com/bgaitanc/agysync/internal/ui"
)

func cmdExportMD(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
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

	svc := newAppService(opts, tr)
	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	sp.Start(tr.T(i18n.KeyProgressExportStarting))

	paths, err := svc.ExportMarkdown(ctx, syncer.ExportMarkdownOptions{
		OutDir:          *outDir,
		OnlyUUID:        *only,
		IncludeThinking: *includeThinking,
		NoIgnore:        *noIgnore,
	}, cliHooks(out, errOut, errStyle, sp))
	sp.Stop()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyExportErr, err)))
		return 1
	}
	fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyExportDone, len(paths), outStyle.Path(*outDir))))
	return 0
}

func cmdRestoreBackup(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var keepCreated *bool
	fs, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("restore-backup", i18n.KeyBackupUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		keepCreated = fs.BoolP("keep-created", "k", false, tr.T(i18n.KeyBackupFlagKeepCreated))
	})
	if done {
		return code
	}

	svc := newAppService(opts, tr)
	if _, _, err := svc.LoadConfig(); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	pos := fs.Args()
	if len(pos) == 0 || pos[0] == "list" {
		list, backupDir, err := svc.ListBackups()
		if err != nil {
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyBackupErrList, err)))
			return 1
		}
		if len(list) == 0 {
			fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyBackupNoneFound, outStyle.Path(backupDir))))
			return 0
		}
		fmt.Fprintln(out, outStyle.LabelLine(tr.T(i18n.KeyBackupAvailable, outStyle.Path(backupDir))))
		for _, b := range list {
			item := tr.T(i18n.KeyBackupItem, outStyle.BoldGreen(b.Timestamp), b.CreatedAt.Format("2006-01-02 15:04:05 UTC"), b.FileCount)
			if len(item) >= 4 && item[:4] == "  - " {
				item = "  " + outStyle.Green("-") + " " + item[4:]
			}
			fmt.Fprintln(out, item)
		}
		return 0
	}

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	sp.Start(tr.T(i18n.KeyProgressRestoringBackup))

	backupPath, restoreErr := svc.RestoreBackup(ctx, app.RestoreBackupOptions{
		Target:      pos[0],
		KeepCreated: *keepCreated,
	}, cliHooks(out, errOut, errStyle, sp))
	sp.Stop()
	if restoreErr != nil {
		switch {
		case errors.Is(restoreErr, syncer.ErrAntigravityRunning):
			fmt.Fprintln(errOut, errStyle.ErrorLine(restoreErr.Error()))
		case errors.Is(restoreErr, app.ErrNoBackupsToRestore):
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyBackupErrNoneToRest)))
		default:
			fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyBackupErrRestore, backupPath, restoreErr)))
		}
		return 1
	}
	fmt.Fprintln(out, outStyle.BoldGreen(tr.T(i18n.KeyBackupRestored, outStyle.Path(backupPath))))
	return 0
}
