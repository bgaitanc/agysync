package app

import (
	"context"
	"os"
	"path/filepath"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/doctor"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/syncer"
)

// AntigravityStatus checks whether Antigravity appears to be running against the configured dir.
func (s *Service) AntigravityStatus(ctx context.Context) (*safety.RunningProcessInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	return s.checker()(cfg.AntigravityDir)
}

// Status runs a read-only synchronization status inspection.
func (s *Service) Status(ctx context.Context, opts syncer.StatusOptions, hooks Hooks) (*syncer.StatusReport, string, error) {
	cfg, cfgPath, err := s.LoadConfig()
	if err != nil {
		return nil, "", err
	}
	rep, err := s.newEngine(cfg, hooks).StatusContext(ctx, opts)
	return rep, cfgPath, err
}

// Push exports local conversations, customizations, projects, and Markdown archive, and
// optionally commits and pushes to Git. Guarded by OpLock.
func (s *Service) Push(ctx context.Context, opts syncer.PushOptions, hooks Hooks) (*syncer.PushReport, error) {
	release, err := s.lock.TryAcquire("push")
	if err != nil {
		return nil, err
	}
	defer release()

	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	return s.newEngine(cfg, hooks).PushContext(ctx, opts)
}

// Pull imports new or newer conversations, projects, and customizations from the sync repo.
// Guarded by OpLock.
func (s *Service) Pull(ctx context.Context, opts syncer.PullOptions, hooks Hooks) (*syncer.PullReport, error) {
	release, err := s.lock.TryAcquire("pull")
	if err != nil {
		return nil, err
	}
	defer release()

	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	return s.newEngine(cfg, hooks).PullContext(ctx, opts)
}

// ListProjects lists local Antigravity projects with conversation counts and duplicate markers.
func (s *Service) ListProjects(ctx context.Context, hooks Hooks) ([]syncer.ProjectListItem, *config.Config, error) {
	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, nil, err
	}
	items, err := s.newEngine(cfg, hooks).ListLocalProjectsContext(ctx)
	return items, cfg, err
}

// MergeProjects reassigns conversations from source project to target project. Guarded by OpLock.
func (s *Service) MergeProjects(ctx context.Context, opts syncer.MergeProjectsOptions, hooks Hooks) (*syncer.MergeProjectsReport, error) {
	release, err := s.lock.TryAcquire("merge_projects")
	if err != nil {
		return nil, err
	}
	defer release()

	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	return s.newEngine(cfg, hooks).MergeProjectsContext(ctx, opts)
}

// ListConversations returns a deterministic list of local conversations for UI selectors.
func (s *Service) ListConversations(ctx context.Context, hooks Hooks) ([]syncer.ConvBrief, error) {
	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	return s.newEngine(cfg, hooks).ListLocalConversationsContext(ctx)
}

// ExportMarkdown exports selected or all local conversations to Markdown without touching Git.
// Falls back to DefaultConfig when ConfigPath is unset and no config.yaml exists yet.
func (s *Service) ExportMarkdown(ctx context.Context, opts syncer.ExportMarkdownOptions, hooks Hooks) ([]string, error) {
	release, err := s.lock.TryAcquire("export_markdown")
	if err != nil {
		return nil, err
	}
	defer release()

	var cfg *config.Config
	if s.opts.ConfigPath != "" {
		cfg, _, err = s.LoadConfig()
	} else {
		p, pErr := config.DefaultConfigPath()
		if pErr == nil {
			if _, stErr := os.Stat(p); stErr == nil {
				cfg, err = config.Load(p)
			}
		}
		if err == nil && cfg == nil {
			cfg, err = config.DefaultConfig()
		}
	}
	if err != nil {
		return nil, err
	}
	return s.newEngine(cfg, hooks).ExportMarkdownContext(ctx, opts)
}

// ListBackups lists available pre-sync backups in cfg.BackupDir.
func (s *Service) ListBackups() ([]safety.BackupSummary, string, error) {
	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, "", err
	}
	list, err := safety.ListBackups(cfg.BackupDir)
	return list, cfg.BackupDir, err
}

// RestoreBackupOptions configures restoring a saved pre-sync backup.
type RestoreBackupOptions struct {
	Target      string `json:"target"`
	KeepCreated bool   `json:"keep_created,omitempty"`
}

// RestoreBackup restores a saved backup ("latest" or timestamp name), refusing if Antigravity
// is running. Guarded by OpLock.
func (s *Service) RestoreBackup(ctx context.Context, opts RestoreBackupOptions, hooks Hooks) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	release, err := s.lock.TryAcquire("restore_backup")
	if err != nil {
		return "", err
	}
	defer release()

	cfg, _, err := s.LoadConfig()
	if err != nil {
		return "", err
	}

	info, err := s.checker()(cfg.AntigravityDir)
	if err == nil && info != nil {
		return "", &syncer.AntigravityRunningError{
			Message: s.tr().T(i18n.KeyBackupErrAgyRunning, info.FormatReason(s.tr())),
		}
	}

	var backupPath string
	if opts.Target == "latest" {
		list, lErr := safety.ListBackups(cfg.BackupDir)
		if lErr != nil || len(list) == 0 {
			return "", ErrNoBackupsToRestore
		}
		backupPath = list[0].Path
	} else {
		backupPath = filepath.Join(cfg.BackupDir, opts.Target)
	}

	if hooks.OnProgress != nil {
		hooks.OnProgress(syncer.ProgressEvent{
			Phase:   string(i18n.KeyProgressRestoringBackup),
			Message: s.tr().T(i18n.KeyProgressRestoringBackup),
		})
	}
	if err := safety.RestoreBackup(backupPath, !opts.KeepCreated); err != nil {
		return backupPath, err
	}
	return backupPath, nil
}

// DoctorOptions configures a health check run through Service.Doctor.
type DoctorOptions struct {
	ResolvedColor string
	OnItem        func(doctor.CheckItem)
}

// Doctor executes all diagnostic checks and returns a structured Report.
func (s *Service) Doctor(ctx context.Context, opts DoctorOptions, hooks Hooks) *doctor.Report {
	return doctor.Run(ctx, doctor.Options{
		ConfigPath:     s.opts.ConfigPath,
		ResolvedColor:  opts.ResolvedColor,
		Translator:     s.tr(),
		Git:            s.git(),
		RunningChecker: s.checker(),
		OnProgress:     hooks.OnProgress,
		OnItem:         opts.OnItem,
	})
}
