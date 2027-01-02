package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/syncer"
)

// ErrNoBackupsToRestore is returned when restore target "latest" finds no backups.
var ErrNoBackupsToRestore = errors.New("no backups available to restore")

// IgnoreFileContent represents raw contents of a shared or local .agysyncignore file.
type IgnoreFileContent struct {
	Path    string `json:"path"`
	Local   bool   `json:"local"`
	Exists  bool   `json:"exists"`
	Content string `json:"content"`
}

// IgnoreValidationResult reports the outcome of validating and saving a .agysyncignore file.
type IgnoreValidationResult struct {
	Path      string `json:"path"`
	Local     bool   `json:"local"`
	RuleCount int    `json:"rule_count"`
}

// IgnoreShowResult summarizes the effective parsed .agysyncignore rules for the current environment.
type IgnoreShowResult struct {
	Env         ignore.Env    `json:"env"`
	RepoPath    string        `json:"repo_path,omitempty"`
	LocalPath   string        `json:"local_path,omitempty"`
	RepoExists  bool          `json:"repo_exists"`
	LocalExists bool          `json:"local_exists"`
	Rules       []ignore.Rule `json:"rules,omitempty"`
}

func resolveIgnorePath(cfg *config.Config, local bool) string {
	if local {
		return config.LocalIgnorePath(cfg)
	}
	return filepath.Join(cfg.RepoPath, ignore.FileName)
}

// IgnorePath resolves the shared or local .agysyncignore path for the configured workspace.
func (s *Service) IgnorePath(local bool) (string, error) {
	cfg, _, err := s.LoadConfig()
	if err != nil {
		return "", err
	}
	return resolveIgnorePath(cfg, local), nil
}

// IgnoreInit writes the localized .agysyncignore template to the shared or local path.
func (s *Service) IgnoreInit(local, force bool, locale string) (string, error) {
	release, err := s.lock.TryAcquire("ignore_init")
	if err != nil {
		return "", err
	}
	defer release()

	cfg, _, err := s.LoadConfig()
	if err != nil {
		return "", err
	}
	target := resolveIgnorePath(cfg, local)
	if _, err := os.Stat(target); err == nil && !force {
		return target, os.ErrExist
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return "", err
	}
	if locale == "" {
		locale = string(s.tr().Locale())
	}
	tmpl := ignore.Template(locale, local)
	if err := os.WriteFile(target, []byte(tmpl), 0o644); err != nil {
		return "", err
	}
	return target, nil
}

// IgnoreRead reads the raw contents of the shared or local .agysyncignore file.
func (s *Service) IgnoreRead(local bool) (*IgnoreFileContent, error) {
	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	target := resolveIgnorePath(cfg, local)
	res := &IgnoreFileContent{
		Path:  target,
		Local: local,
	}
	data, err := os.ReadFile(target)
	if os.IsNotExist(err) {
		return res, nil
	}
	if err != nil {
		return nil, err
	}
	res.Exists = true
	res.Content = string(data)
	return res, nil
}

// IgnoreSaveAndValidate validates content using the exact ignore parser before atomically writing
// it to the shared or local .agysyncignore path so invalid rules never overwrite a working file.
func (s *Service) IgnoreSaveAndValidate(local bool, content string) (*IgnoreValidationResult, error) {
	release, err := s.lock.TryAcquire("ignore_save")
	if err != nil {
		return nil, err
	}
	defer release()

	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	target := resolveIgnorePath(cfg, local)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return nil, err
	}

	tmp, err := os.CreateTemp(filepath.Dir(target), ".agysyncignore-tmp-*")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}

	env := ignore.NewEnv(runtime.GOOS, cfg.MachineName, cfg.Tags)
	var m *ignore.Matcher
	if local {
		m, err = ignore.LoadFiles("", tmpPath, env)
	} else {
		m, err = ignore.LoadFiles(tmpPath, "", env)
	}
	if err != nil {
		var pe *ignore.ParseError
		if errors.As(err, &pe) && pe.Source == tmpPath {
			pe.Source = target
		}
		return nil, err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return nil, err
	}
	cleanup = false
	return &IgnoreValidationResult{
		Path:      target,
		Local:     local,
		RuleCount: m.RuleCount(),
	}, nil
}

// IgnoreShow parses and returns active .agysyncignore rules for the current machine environment.
func (s *Service) IgnoreShow(local bool) (*IgnoreShowResult, error) {
	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	env := ignore.NewEnv(runtime.GOOS, cfg.MachineName, cfg.Tags)
	repoPath := filepath.Join(cfg.RepoPath, ignore.FileName)
	localPath := config.LocalIgnorePath(cfg)
	loadRepo := repoPath
	if local {
		loadRepo = ""
	}
	m, err := ignore.LoadFiles(loadRepo, localPath, env)
	if err != nil {
		return nil, err
	}
	return &IgnoreShowResult{
		Env:         env,
		RepoPath:    repoPath,
		LocalPath:   localPath,
		RepoExists:  m.RepoExists,
		LocalExists: m.LocalExists,
		Rules:       m.Rules,
	}, nil
}

// IgnoreCheck evaluates .agysyncignore rules against local and repo items under the active or simulated Env.
func (s *Service) IgnoreCheck(ctx context.Context, opts syncer.CheckIgnoreOptions, hooks Hooks) (*syncer.CheckIgnoreReport, error) {
	cfg, _, err := s.LoadConfig()
	if err != nil {
		return nil, err
	}
	eng := s.newEngine(cfg, hooks)
	if opts.EnvOverride != nil {
		envCopy := *opts.EnvOverride
		eng.EnvOverride = &envCopy
	}
	return eng.CheckIgnoreContext(ctx, opts)
}
