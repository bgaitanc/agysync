package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/gitrepo"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/syncer"
)

// Options configures a Service instance shared by CLI, Web UI, or desktop adapters.
type Options struct {
	ConfigPath        string
	Translator        *i18n.Translator
	Git               gitrepo.Client
	RunningChecker    safety.RunningChecker
	NonInteractiveGit bool
}

// Hooks carries optional streaming callbacks and writers for an individual operation.
type Hooks struct {
	OnProgress func(syncer.ProgressEvent)
	OnWarning  func(syncer.WarningEvent)
	Out        io.Writer
	Err        io.Writer
}

// Service is the application-layer facade over config, syncer, doctor, ignore, and safety packages.
type Service struct {
	opts Options
	lock OpLock
}

// NewService constructs a Service with sensible defaults.
func NewService(opts Options) *Service {
	if opts.Git == nil {
		opts.Git = gitrepo.NewCLIClient(opts.NonInteractiveGit)
	}
	if opts.RunningChecker == nil {
		opts.RunningChecker = safety.CheckAntigravityRunning
	}
	return &Service{opts: opts}
}

// WithConfigPath returns a lightweight Service view targeting cfgPath while sharing the same Git
// client, RunningChecker, and Translator. Note: it owns its own OpLock if constructed anew.
func (s *Service) ConfigPath() string {
	return s.opts.ConfigPath
}

// SetTranslator updates the active translator on the service.
func (s *Service) SetTranslator(tr *i18n.Translator) {
	s.opts.Translator = tr
}

// ActiveOperation returns the name of the currently active mutating operation, if any.
func (s *Service) ActiveOperation() string {
	return s.lock.ActiveOperation()
}

func (s *Service) tr() *i18n.Translator {
	if s.opts.Translator != nil {
		return s.opts.Translator
	}
	return i18n.Default()
}

func (s *Service) git() gitrepo.Client {
	if s.opts.Git != nil {
		return s.opts.Git
	}
	return gitrepo.NewCLIClient(s.opts.NonInteractiveGit)
}

func (s *Service) checker() safety.RunningChecker {
	if s.opts.RunningChecker != nil {
		return s.opts.RunningChecker
	}
	return safety.CheckAntigravityRunning
}

// ResolveConfigPath resolves the explicit ConfigPath or the OS default path.
func (s *Service) ResolveConfigPath() (string, error) {
	if strings.TrimSpace(s.opts.ConfigPath) != "" {
		return s.opts.ConfigPath, nil
	}
	return config.DefaultConfigPath()
}

// LoadConfig loads the effective config.yaml or returns a localized "run init first" error.
func (s *Service) LoadConfig() (*config.Config, string, error) {
	cfgPath, err := s.ResolveConfigPath()
	if err != nil {
		return nil, "", err
	}
	if _, err := os.Stat(cfgPath); os.IsNotExist(err) {
		return nil, cfgPath, &ConfigMissingError{
			Path:    cfgPath,
			Message: fmt.Sprintf("read config %q: %v\n%s", cfgPath, err, s.tr().T(i18n.KeyCLIRunInitFirst)),
		}
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, cfgPath, fmt.Errorf("%w\n%s", err, s.tr().T(i18n.KeyCLIRunInitFirst))
	}
	return cfg, cfgPath, nil
}

// ConfigMissingError signals that config.yaml does not exist yet.
type ConfigMissingError struct {
	Path    string
	Message string
}

func (e *ConfigMissingError) Error() string { return e.Message }

// InitOptions configures initializing or overwriting config.yaml.
type InitOptions struct {
	Language       string            `json:"language,omitempty"`
	MachineName    string            `json:"machine_name,omitempty"`
	RemoteURL      string            `json:"remote_url,omitempty"`
	RepoPath       string            `json:"repo_path,omitempty"`
	Branch         string            `json:"branch,omitempty"`
	AntigravityDir string            `json:"antigravity_dir,omitempty"`
	ConfigDir      string            `json:"config_dir,omitempty"`
	ExtraRoots     map[string]string `json:"extra_roots,omitempty"`
	Force          bool              `json:"force,omitempty"`
	CloneRepo      bool              `json:"clone_repo,omitempty"`
}

// InitResult reports the outcome of Service.Init.
type InitResult struct {
	ConfigPath string         `json:"config_path"`
	Config     *config.Config `json:"config"`
	RepoReady  bool           `json:"repo_ready"`
	RepoErr    error          `json:"-"`
}

// BuildInitConfig constructs a defaulted Config populated with InitOptions and suggested roots
// without writing to disk. Useful for pre-populating CLI prompts and UI wizard forms.
func (s *Service) BuildInitConfig(opts InitOptions) (*config.Config, string, error) {
	cfgPath, err := s.ResolveConfigPath()
	if err != nil {
		return nil, "", err
	}
	cfg, err := config.DefaultConfig()
	if err != nil {
		return nil, cfgPath, err
	}
	if strings.TrimSpace(opts.Language) != "" {
		if normLoc, ok := i18n.Normalize(opts.Language); ok {
			cfg.Language = string(normLoc)
		}
	}
	if opts.AntigravityDir != "" {
		cfg.AntigravityDir = opts.AntigravityDir
	}
	if opts.ConfigDir != "" {
		cfg.ConfigDir = opts.ConfigDir
	}
	if suggested, sErr := config.SuggestRoots(cfg.ConfigDir, ""); sErr == nil && len(suggested) > 0 {
		cfg.Roots = suggested
	}
	if opts.MachineName != "" {
		cfg.MachineName = opts.MachineName
	}
	if opts.RemoteURL != "" {
		cfg.RemoteURL = opts.RemoteURL
	}
	if opts.RepoPath != "" {
		cfg.RepoPath = opts.RepoPath
	}
	if opts.Branch != "" {
		cfg.Branch = opts.Branch
	}
	for k, v := range opts.ExtraRoots {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			cfg.Roots[k] = v
		}
	}
	return cfg, cfgPath, nil
}

// SaveInitConfig persists cfg to cfgPath and optionally clones/prepares the Git repository.
func (s *Service) SaveInitConfig(ctx context.Context, cfgPath string, cfg *config.Config, cloneRepo bool, hooks Hooks) (*InitResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	release, err := s.lock.TryAcquire("init")
	if err != nil {
		return nil, err
	}
	defer release()

	if err := config.Save(cfgPath, cfg); err != nil {
		return nil, err
	}
	res := &InitResult{
		ConfigPath: cfgPath,
		Config:     cfg,
	}
	if cloneRepo && strings.TrimSpace(cfg.RemoteURL) != "" {
		if hooks.OnProgress != nil {
			hooks.OnProgress(syncer.ProgressEvent{
				Phase:   string(i18n.KeyProgressGitPrepare),
				Message: s.tr().T(i18n.KeyProgressGitPrepare),
			})
		}
		if err := s.git().EnsureRepo(ctx, cfg.RepoPath, cfg.RemoteURL, cfg.Branch); err != nil {
			res.RepoErr = err
			return res, nil
		}
		res.RepoReady = true
	}
	return res, nil
}

// Init builds, saves, and optionally prepares the data repo in one step.
func (s *Service) Init(ctx context.Context, opts InitOptions, hooks Hooks) (*InitResult, error) {
	cfg, cfgPath, err := s.BuildInitConfig(opts)
	if err != nil {
		return nil, err
	}
	if !opts.Force {
		if _, err := os.Stat(cfgPath); err == nil {
			return nil, os.ErrExist
		}
	}
	return s.SaveInitConfig(ctx, cfgPath, cfg, opts.CloneRepo, hooks)
}

// RemoteMismatchInfo describes a difference between config.yaml remote_url and repo_path/.git origin.
type RemoteMismatchInfo struct {
	RepoPath    string `json:"repo_path"`
	GitURL      string `json:"git_url"`
	ConfigURL   string `json:"config_url"`
	ConfigEmpty bool   `json:"config_empty"`
}

// ConfigMutationResult summarizes a SetConfig or UnsetConfig change.
type ConfigMutationResult struct {
	ConfigPath     string              `json:"config_path"`
	Config         *config.Config      `json:"config"`
	Key            string              `json:"key"`
	Value          string              `json:"value"`
	Removed        bool                `json:"removed,omitempty"`
	RemoteMismatch *RemoteMismatchInfo `json:"remote_mismatch,omitempty"`
}

// ListConfig returns all effective configuration entries in deterministic dot-notation order.
func (s *Service) ListConfig() ([]config.Entry, string, error) {
	cfg, cfgPath, err := s.LoadConfig()
	if err != nil {
		return nil, "", err
	}
	return config.ListEntries(cfg), cfgPath, nil
}

// GetConfig returns the formatted value for a dot-notation configuration key.
func (s *Service) GetConfig(key string) (string, error) {
	cfg, _, err := s.LoadConfig()
	if err != nil {
		return "", err
	}
	return config.GetValue(cfg, key)
}

// SetConfig validates, updates, and persists a configuration key.
func (s *Service) SetConfig(ctx context.Context, key, val string) (*ConfigMutationResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	release, err := s.lock.TryAcquire("config_set")
	if err != nil {
		return nil, err
	}
	defer release()

	cfg, cfgPath, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	key = strings.TrimSpace(key)
	normVal, err := config.SetValue(cfg, key, val)
	if err != nil {
		return nil, err
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		return nil, err
	}
	res := &ConfigMutationResult{
		ConfigPath: cfgPath,
		Config:     cfg,
		Key:        key,
		Value:      normVal,
	}
	if key == "remote_url" {
		res.RemoteMismatch = s.checkRemoteMismatch(ctx, cfg)
	}
	return res, nil
}

// UnsetConfig removes a roots.<name> entry or resets a setting to its default value.
func (s *Service) UnsetConfig(ctx context.Context, key string) (*ConfigMutationResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	release, err := s.lock.TryAcquire("config_unset")
	if err != nil {
		return nil, err
	}
	defer release()

	cfg, cfgPath, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	key = strings.TrimSpace(key)
	removed, newVal, err := config.UnsetValue(cfg, key)
	if err != nil {
		return nil, err
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		return nil, err
	}
	res := &ConfigMutationResult{
		ConfigPath: cfgPath,
		Config:     cfg,
		Key:        key,
		Value:      newVal,
		Removed:    removed,
	}
	if key == "remote_url" {
		res.RemoteMismatch = s.checkRemoteMismatch(ctx, cfg)
	}
	return res, nil
}

func (s *Service) checkRemoteMismatch(ctx context.Context, cfg *config.Config) *RemoteMismatchInfo {
	if _, err := os.Stat(filepath.Join(cfg.RepoPath, ".git")); err != nil {
		return nil
	}
	gitURL, err := s.git().RemoteURL(ctx, cfg.RepoPath, "origin")
	if err != nil || gitURL == "" || gitURL == cfg.RemoteURL {
		return nil
	}
	return &RemoteMismatchInfo{
		RepoPath:    cfg.RepoPath,
		GitURL:      gitURL,
		ConfigURL:   cfg.RemoteURL,
		ConfigEmpty: cfg.RemoteURL == "",
	}
}

func (s *Service) newEngine(cfg *config.Config, hooks Hooks) *syncer.Engine {
	eng := syncer.NewEngine(cfg)
	eng.Translator = s.tr()
	eng.Git = s.git()
	eng.RunningChecker = s.checker()
	eng.Out = hooks.Out
	eng.Err = hooks.Err
	eng.OnProgress = hooks.OnProgress
	eng.OnWarning = hooks.OnWarning
	return eng
}
