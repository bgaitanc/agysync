package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/pflag"

	"github.com/bgaitanc/agysync/internal/app"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ui"
)

func cmdInit(ctx context.Context, opts globalOpts, args []string, in io.Reader, out, errOut io.Writer, tr *i18n.Translator, outStyle, errStyle *ui.Style) int {
	var remote, machine, repoPath, branch, agyDir, cfgDir *string
	var nonInteractive, force *bool
	_, opts, tr, outStyle, errStyle, _, done, code := parseSubFlags("init", i18n.KeyInitUsageHeader, opts, args, tr, out, errOut, outStyle, errStyle, func(fs *pflag.FlagSet, tr *i18n.Translator) {
		remote = fs.StringP("remote", "r", "", tr.T(i18n.KeyInitFlagRemote))
		machine = fs.StringP("machine", "m", "", tr.T(i18n.KeyInitFlagMachine))
		repoPath = fs.StringP("repo-path", "p", "", tr.T(i18n.KeyInitFlagRepoPath))
		branch = fs.StringP("branch", "b", "", tr.T(i18n.KeyInitFlagBranch))
		agyDir = fs.StringP("antigravity-dir", "a", "", tr.T(i18n.KeyInitFlagAgyDir))
		cfgDir = fs.StringP("config-dir", "d", "", tr.T(i18n.KeyInitFlagCfgDir))
		nonInteractive = fs.BoolP("non-interactive", "y", false, tr.T(i18n.KeyInitFlagNonInteractive))
		force = fs.BoolP("force", "f", false, tr.T(i18n.KeyInitFlagForce))
	})
	if done {
		return code
	}

	svc := newAppService(opts, tr)
	initLang := ""
	if strings.TrimSpace(opts.lang) != "" {
		if normLoc, ok := i18n.Normalize(opts.lang); ok {
			initLang = string(normLoc)
		}
	}
	cfg, cfgPath, err := svc.BuildInitConfig(app.InitOptions{
		Language:       initLang,
		MachineName:    *machine,
		RemoteURL:      *remote,
		RepoPath:       *repoPath,
		Branch:         *branch,
		AntigravityDir: *agyDir,
		ConfigDir:      *cfgDir,
	})
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyCLIErrorPrefix, err)))
		return 1
	}

	if _, err := os.Stat(cfgPath); err == nil && !*force && *nonInteractive {
		fmt.Fprintln(errOut, errStyle.Red(tr.T(i18n.KeyInitFileExists, cfgPath)))
		return 1
	}

	var reader *bufio.Reader
	if !*nonInteractive {
		reader = bufio.NewReader(in)
		if _, err := os.Stat(cfgPath); err == nil && !*force {
			ans := promptLine(reader, out, tr.T(i18n.KeyInitPromptOverwrite, cfgPath), "n", outStyle)
			if !isAffirmative(ans) {
				fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyInitCancelled)))
				return 0
			}
		}

		for {
			langAns := promptLine(reader, out, tr.T(i18n.KeyInitPromptLanguage, cfg.Language), cfg.Language, outStyle)
			if normLoc, ok := i18n.Normalize(langAns); ok {
				cfg.Language = string(normLoc)
				tr = i18n.New(normLoc)
				svc.SetTranslator(tr)
				break
			}
			fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyInitInvalidLanguage, langAns)))
		}

		cfg.MachineName = promptLine(reader, out, tr.T(i18n.KeyInitPromptMachine, cfg.MachineName), cfg.MachineName, outStyle)
		cfg.RemoteURL = promptLine(reader, out, tr.T(i18n.KeyInitPromptRemoteURL, cfg.RemoteURL), cfg.RemoteURL, outStyle)
		cfg.RepoPath = promptLine(reader, out, tr.T(i18n.KeyInitPromptRepoPath, cfg.RepoPath), cfg.RepoPath, outStyle)

		fmt.Fprintln(out)
		fmt.Fprintln(out, outStyle.BoldCyan(tr.T(i18n.KeyInitDetectedRoots)))
		printRoots(out, cfg.Roots, outStyle)
		extra := promptLine(reader, out, tr.T(i18n.KeyInitPromptAddRoot), "", outStyle)
		for strings.TrimSpace(extra) != "" {
			if k, v, ok := strings.Cut(extra, "="); ok {
				k = strings.TrimSpace(k)
				v = strings.TrimSpace(v)
				if k != "" && v != "" {
					cfg.Roots[k] = v
				}
			} else {
				fmt.Fprintln(out, outStyle.Yellow(tr.T(i18n.KeyInitInvalidRootFormat)))
			}
			extra = promptLine(reader, out, tr.T(i18n.KeyInitPromptAnotherRoot), "", outStyle)
		}
	}

	res, err := svc.SaveInitConfig(ctx, cfgPath, cfg, false, app.Hooks{})
	if err != nil {
		fmt.Fprintln(errOut, errStyle.ErrorLine(tr.T(i18n.KeyInitErrSavingConfig, err)))
		return 1
	}

	fmt.Fprintln(out)
	fmt.Fprintln(out, outStyle.StyleBeforeColon(tr.T(i18n.KeyInitSavedConfig, outStyle.Path(res.ConfigPath)), outStyle.BoldGreen))
	fmt.Fprintln(out, outStyle.BoldCyan(tr.T(i18n.KeyInitConfiguredRoots)))
	printRoots(out, cfg.Roots, outStyle)

	if cfg.RemoteURL != "" && !*nonInteractive {
		if reader == nil {
			reader = bufio.NewReader(in)
		}
		ans := promptLine(reader, out, tr.T(i18n.KeyInitPromptCloneRepo), "y", outStyle)
		if isAffirmative(ans) {
			sp := newCLISpinner(errOut, errStyle)
			defer sp.Stop()
			sp.Start(tr.T(i18n.KeyProgressGitPrepare))
			cloneRes, cloneErr := svc.SaveInitConfig(ctx, cfgPath, cfg, true, cliHooks(out, errOut, errStyle, sp))
			sp.Stop()
			if cloneErr != nil {
				fmt.Fprintln(errOut, errStyle.WarnLine(tr.T(i18n.KeyInitWarnPrepareRepo, cloneErr)))
				return 1
			}
			if cloneRes.RepoErr != nil {
				fmt.Fprintln(errOut, errStyle.WarnLine(tr.T(i18n.KeyInitWarnPrepareRepo, cloneRes.RepoErr)))
				return 1
			}
			fmt.Fprintln(out, outStyle.StyleBeforeColon(tr.T(i18n.KeyInitRepoReady, outStyle.Path(cfg.RepoPath)), outStyle.BoldGreen))
		}
	}
	return 0
}
