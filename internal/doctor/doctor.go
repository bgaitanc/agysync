package doctor

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/gitrepo"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/syncer"
)

// Severity classifies the result of a single diagnostic check.
type Severity string

const (
	SeverityOK    Severity = "ok"
	SeverityWarn  Severity = "warn"
	SeverityError Severity = "error"
)

// CheckItem describes the result of a single health check.
type CheckItem struct {
	ID       string   `json:"id"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
	Detail   string   `json:"detail,omitempty"`
}

// Report aggregates all diagnostic checks performed by Run.
type Report struct {
	Checks      []CheckItem `json:"checks"`
	HasErrors   bool        `json:"has_errors"`
	HasWarnings bool        `json:"has_warnings"`
}

// Options configures a diagnostic run.
type Options struct {
	ConfigPath     string
	ResolvedColor  string
	Translator     *i18n.Translator
	Git            gitrepo.Client
	RunningChecker safety.RunningChecker
	OnProgress     func(syncer.ProgressEvent)
	OnItem         func(CheckItem)
}

func (o Options) tr() *i18n.Translator {
	if o.Translator != nil {
		return o.Translator
	}
	return i18n.Default()
}

func (o Options) git() gitrepo.Client {
	if o.Git != nil {
		return o.Git
	}
	return gitrepo.NewCLIClient(false)
}

func (o Options) checker() safety.RunningChecker {
	if o.RunningChecker != nil {
		return o.RunningChecker
	}
	return safety.CheckAntigravityRunning
}

func (o Options) progress(key i18n.Key, current, total int) {
	if o.OnProgress == nil {
		return
	}
	o.OnProgress(syncer.ProgressEvent{
		Phase:   string(key),
		Message: o.tr().T(key),
		Current: current,
		Total:   total,
	})
}

func (r *Report) emit(onItem func(CheckItem), item CheckItem) {
	r.Checks = append(r.Checks, item)
	switch item.Severity {
	case SeverityError:
		r.HasErrors = true
	case SeverityWarn:
		r.HasWarnings = true
	}
	if onItem != nil {
		onItem(item)
	}
}

// Run performs all environment, configuration, SQLite integrity, customizations, ignore-rule,
// and remote Git connectivity checks without mutating user data.
func Run(ctx context.Context, opts Options) *Report {
	if ctx == nil {
		ctx = context.Background()
	}
	tr := opts.tr()
	git := opts.git()
	rep := &Report{}

	emit := func(id string, sev Severity, key i18n.Key, args ...any) {
		rep.emit(opts.OnItem, CheckItem{
			ID:       id,
			Severity: sev,
			Message:  tr.T(key, args...),
		})
	}

	if gitVer, err := git.CheckGitInstalled(ctx); err != nil {
		emit("git", SeverityError, i18n.KeyDoctorGitErr, err)
	} else {
		emit("git", SeverityOK, i18n.KeyDoctorGitOK, gitVer)
	}

	cfgPath := opts.ConfigPath
	if cfgPath == "" {
		p, err := config.DefaultConfigPath()
		if err != nil {
			emit("config", SeverityError, i18n.KeyDoctorCfgErr, err)
			return rep
		}
		cfgPath = p
	}
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		emit("config", SeverityError, i18n.KeyDoctorCfgErr, tr.T(i18n.KeyCLIRunInitFirst))
		return rep
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		emit("config", SeverityError, i18n.KeyDoctorCfgErr, err)
		return rep
	}
	emit("config", SeverityOK, i18n.KeyDoctorCfgOK, cfgPath, cfg.MachineName, tr.Locale())

	if strings.TrimSpace(cfg.Language) != "" {
		if _, ok := i18n.Normalize(cfg.Language); !ok {
			emit("language", SeverityWarn, i18n.KeyDoctorLangInvalid, cfg.Language, tr.Locale())
		}
	}
	if strings.TrimSpace(cfg.Color) != "" {
		if _, ok := config.NormalizeColorMode(cfg.Color); !ok {
			resolved := opts.ResolvedColor
			if resolved == "" {
				resolved = "auto"
			}
			emit("color", SeverityWarn, i18n.KeyDoctorColorInvalid, cfg.Color, resolved)
		}
	}

	if st, err := os.Stat(cfg.AntigravityDir); err != nil || !st.IsDir() {
		emit("antigravity_dir", SeverityError, i18n.KeyDoctorAgyDirMissing, cfg.AntigravityDir)
	} else {
		emit("antigravity_dir", SeverityOK, i18n.KeyDoctorAgyDirOK, cfg.AntigravityDir)
	}

	if info, err := opts.checker()(cfg.AntigravityDir); err != nil {
		emit("daemon", SeverityWarn, i18n.KeyDoctorDaemonErr, err)
	} else if info != nil {
		emit("daemon", SeverityWarn, i18n.KeyDoctorDaemonRunning, info.FormatReason(tr))
	} else {
		emit("daemon", SeverityOK, i18n.KeyDoctorDaemonClosed)
	}

	if ctx.Err() != nil {
		return rep
	}

	sumDB := filepath.Join(cfg.AntigravityDir, "conversation_summaries.db")
	if _, err := os.Stat(sumDB); err == nil {
		opts.progress(i18n.KeyProgressCheckingSummaries, 0, 0)
		integrityErr := store.CheckIntegrity(sumDB)
		if integrityErr != nil {
			emit("summaries_db", SeverityError, i18n.KeyDoctorSumDBErr, integrityErr)
		} else {
			sums, readErr := store.ReadAllSummaries(sumDB)
			if readErr != nil {
				emit("summaries_db", SeverityError, i18n.KeyDoctorSumDBReadErr, readErr)
			} else {
				emit("summaries_db", SeverityOK, i18n.KeyDoctorSumDBOK, len(sums))
				mapper := pathmap.New(cfg.Roots, "")
				for _, s := range sums {
					for _, u := range s.WorkspaceURIs {
						mapper.ToPortable(u)
					}
				}
				if unmapped := mapper.Unmapped(); len(unmapped) > 0 {
					emit("unmapped_uris", SeverityWarn, i18n.KeyDoctorURIsUnmapped, len(unmapped), unmapped[0])
				} else {
					emit("unmapped_uris", SeverityOK, i18n.KeyDoctorURIsOK)
				}
			}
		}
	} else {
		emit("summaries_db", SeverityWarn, i18n.KeyDoctorSumDBMissing, sumDB)
	}

	// Check individual conversation DB integrity (read-only PRAGMA integrity_check).
	convsDir := filepath.Join(cfg.AntigravityDir, "conversations")
	if entries, err := os.ReadDir(convsDir); err == nil {
		var dbFiles []string
		for _, ent := range entries {
			if !ent.IsDir() && strings.HasSuffix(ent.Name(), ".db") {
				dbFiles = append(dbFiles, ent.Name())
			}
		}
		totalDB := len(dbFiles)
		badDB := 0
		if totalDB > 0 {
			opts.progress(i18n.KeyProgressCheckingConvDBs, 0, 0)
		}
		for i, name := range dbFiles {
			if ctx.Err() != nil {
				return rep
			}
			opts.progress(i18n.KeyProgressCheckingConvDBs, i+1, totalDB)
			if err := store.CheckIntegrity(filepath.Join(convsDir, name)); err != nil {
				badDB++
				emit("conv_db", SeverityError, i18n.KeyDoctorConvDBCorrupt, name, err)
			}
		}
		if badDB == 0 {
			emit("conv_db", SeverityOK, i18n.KeyDoctorConvDBOK, totalDB, totalDB)
		}
	}

	if ctx.Err() != nil {
		return rep
	}

	// Check global customizations (rules, skills, plugins inventory, mcp_config opt-in).
	opts.progress(i18n.KeyProgressStatusCustomizations, 0, 0)
	custSt, custErr := customizations.Status(customizations.Options{
		MachineName:            cfg.MachineName,
		GeminiDir:              cfg.GeminiDir,
		ConfigDir:              cfg.ConfigDir,
		RepoDir:                cfg.RepoPath,
		IncludeRules:           cfg.Sync.GlobalRulesEnabled(),
		IncludeSkills:          cfg.Sync.GlobalSkillsEnabled(),
		IncludePluginsManifest: cfg.Sync.PluginsManifestEnabled(),
		IncludeMCPConfig:       cfg.Sync.MCPConfigEnabled(),
		MaxFileSizeBytes:       int64(cfg.Sync.MaxFileSizeMB) * 1024 * 1024,
		Translator:             tr,
	})
	if custErr == nil {
		mcpMode := tr.T(i18n.KeyStatusDisabled)
		if cfg.Sync.MCPConfigEnabled() {
			mcpMode = tr.T(i18n.KeyStatusEnabled)
		}
		emit("customizations", SeverityOK, i18n.KeyDoctorCustOK,
			custSt.LocalRules, len(custSt.LocalSkills), strings.Join(custSt.LocalSkills, ", "), custSt.PluginsCount, mcpMode)
	}

	// Validate shared and optional local .agysyncignore files.
	repoIgnorePath := filepath.Join(cfg.RepoPath, ignore.FileName)
	localIgnorePath := config.LocalIgnorePath(cfg)
	env := ignore.NewEnv(runtime.GOOS, cfg.MachineName, cfg.Tags)
	for _, ig := range []struct {
		scope string
		path  string
	}{
		{"repo", repoIgnorePath},
		{"local", localIgnorePath},
	} {
		if ig.path == "" {
			continue
		}
		if _, stErr := os.Stat(ig.path); stErr != nil {
			if os.IsNotExist(stErr) {
				emit("ignore_"+ig.scope, SeverityOK, i18n.KeyDoctorIgnoreMissing, ig.scope, ig.path)
			}
			continue
		}
		var m *ignore.Matcher
		var igErr error
		if ig.scope == "repo" {
			m, igErr = ignore.LoadFiles(ig.path, "", env)
		} else {
			m, igErr = ignore.LoadFiles("", ig.path, env)
		}
		if igErr != nil {
			emit("ignore_"+ig.scope, SeverityError, i18n.KeyDoctorIgnoreErr, ig.scope, igErr)
		} else {
			emit("ignore_"+ig.scope, SeverityOK, i18n.KeyDoctorIgnoreOK, ig.scope, ig.path, m.RuleCount())
		}
	}

	if ctx.Err() != nil {
		return rep
	}

	// Check repo remote connectivity if initialized.
	if _, err := os.Stat(filepath.Join(cfg.RepoPath, ".git")); err == nil {
		if git.HasRemote(ctx, cfg.RepoPath, "origin") {
			opts.progress(i18n.KeyProgressCheckingRemote, 0, 0)
			remoteErr := git.CheckRemoteAccess(ctx, cfg.RepoPath)
			if remoteErr != nil {
				emit("remote", SeverityWarn, i18n.KeyDoctorRemoteErr, cfg.RemoteURL, remoteErr)
			} else {
				emit("remote", SeverityOK, i18n.KeyDoctorRemoteOK, cfg.RepoPath)
			}
		} else {
			emit("remote", SeverityWarn, i18n.KeyDoctorNoOrigin, cfg.RepoPath)
		}
	} else {
		emit("remote", SeverityWarn, i18n.KeyDoctorRepoNotCloned, cfg.RepoPath)
	}

	return rep
}
