package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"runtime"

	"github.com/spf13/pflag"

	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/gitrepo"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/syncer"
	"github.com/bgaitanc/agysync/internal/ui"
)

func cmdStatus(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var noIgnore *bool
	_, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("status", i18n.KeyStatusUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		noIgnore = fs.BoolP("no-ignore", "I", false, tr.T(i18n.KeyStatusFlagNoIgnore))
	})
	if done {
		return code
	}

	svc := newAppService(opts, tr)
	cfg, cfgPath, err := svc.LoadConfig()
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	sp.Start(tr.T(i18n.KeyProgressStatusStarting))

	rep, _, err := svc.Status(ctx, syncer.StatusOptions{NoIgnore: *noIgnore}, cliHooks(out, errOut, errStyle, sp))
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

func cmdPush(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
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

	svc := newAppService(opts, tr)
	if _, _, err := svc.LoadConfig(); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	sp.Start(tr.T(i18n.KeyProgressPushStarting))

	rep, err := svc.Push(ctx, syncer.PushOptions{
		OnlyUUID:        *only,
		Pretend:         *pretend,
		NoGitPush:       *noGitPush,
		IncludeThinking: *includeThinking,
		Force:           *force,
		Prune:           *prune,
		PruneIgnored:    *pruneIgnored,
		NoIgnore:        *noIgnore,
		CommitMessage:   *msg,
	}, cliHooks(out, errOut, errStyle, sp))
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

func cmdPull(ctx context.Context, opts globalOpts, args []string, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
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

	svc := newAppService(opts, tr)
	if _, _, err := svc.LoadConfig(); err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	sp := newCLISpinner(errOut, errStyle)
	defer sp.Stop()
	sp.Start(tr.T(i18n.KeyProgressPullStarting))

	rep, err := svc.Pull(ctx, syncer.PullOptions{
		OnlyUUID:        *only,
		Pretend:         *pretend,
		NoBackup:        *noBackup,
		ForceOverwrite:  *forceOverwrite,
		RefreshHubCache: *refreshHubCache,
		Prune:           *prune,
		PruneIgnored:    *pruneIgnored,
		NoIgnore:        *noIgnore,
	}, cliHooks(out, errOut, errStyle, sp))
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
