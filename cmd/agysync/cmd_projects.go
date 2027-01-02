package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"

	"github.com/spf13/pflag"

	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/syncer"
	"github.com/bgaitanc/agysync/internal/ui"
)

func cmdMergeProjects(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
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

	svc := newAppService(opts, tr)
	if _, _, err := svc.LoadConfig(); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()

	if *listOnly {
		sp.Start(tr.T(i18n.KeyProgressScanLocal))
		items, cfg, err := svc.ListProjects(ctx, cliHooks(out, errOut, errStyle, sp))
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
	rep, err := svc.MergeProjects(ctx, syncer.MergeProjectsOptions{
		Source:        pos[0],
		Target:        pos[1],
		NewName:       *newName,
		Pretend:       *pretend,
		NoBackup:      *noBackup,
		NoRepoCleanup: *noRepoCleanup,
	}, cliHooks(out, errOut, errStyle, sp))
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
