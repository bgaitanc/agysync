package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/bgaitanc/agysync/internal/pathmap"
)

const (
	// EnvConfigPath overrides the default config.yaml path when set.
	EnvConfigPath = "AGYSYNC_CONFIG"
	// EnvLanguage overrides the configured UI language when set.
	EnvLanguage = "AGYSYNC_LANG"
	// EnvColor overrides the configured ANSI color mode when set.
	EnvColor        = "AGYSYNC_COLOR"
	defaultBranch   = "main"
	defaultLanguage = "auto"
	defaultColor    = "auto"
)

// BoolPtr returns a pointer to b.
func BoolPtr(b bool) *bool { return &b }

// SyncOptions controls synchronization and archive behavior.
type SyncOptions struct {
	IncludeStepOutputs     bool  `yaml:"include_step_outputs" json:"include_step_outputs"`
	IncludeThinkingInMD    bool  `yaml:"include_thinking_in_md" json:"include_thinking_in_md"`
	MaxFileSizeMB          int   `yaml:"max_file_size_mb" json:"max_file_size_mb"`
	KeepPreSyncBackups     int   `yaml:"keep_pre_sync_backups" json:"keep_pre_sync_backups"`
	IncludeGlobalRules     *bool `yaml:"include_global_rules,omitempty" json:"include_global_rules,omitempty"`
	IncludeGlobalSkills    *bool `yaml:"include_global_skills,omitempty" json:"include_global_skills,omitempty"`
	IncludePluginsManifest *bool `yaml:"include_plugins_manifest,omitempty" json:"include_plugins_manifest,omitempty"`
	IncludeMCPConfig       *bool `yaml:"include_mcp_config,omitempty" json:"include_mcp_config,omitempty"`
}

// GlobalRulesEnabled reports whether global GEMINI.md/AGENTS.md sync is enabled (default true).
func (s SyncOptions) GlobalRulesEnabled() bool {
	return s.IncludeGlobalRules == nil || *s.IncludeGlobalRules
}

// GlobalSkillsEnabled reports whether global skills sync is enabled (default true).
func (s SyncOptions) GlobalSkillsEnabled() bool {
	return s.IncludeGlobalSkills == nil || *s.IncludeGlobalSkills
}

// PluginsManifestEnabled reports whether plugins-installed.json inventory export is enabled (default true).
func (s SyncOptions) PluginsManifestEnabled() bool {
	return s.IncludePluginsManifest == nil || *s.IncludePluginsManifest
}

// MCPConfigEnabled reports whether opt-in mcp_config.json sync is enabled (default false).
func (s SyncOptions) MCPConfigEnabled() bool {
	return s.IncludeMCPConfig != nil && *s.IncludeMCPConfig
}

// Config holds the machine-local settings for agysync (never committed to the data repo).
type Config struct {
	MachineName    string            `yaml:"machine_name" json:"machine_name"`
	Tags           []string          `yaml:"tags,omitempty" json:"tags,omitempty"`
	Language       string            `yaml:"language,omitempty" json:"language,omitempty"`
	Color          string            `yaml:"color,omitempty" json:"color,omitempty"`
	GeminiDir      string            `yaml:"gemini_dir,omitempty" json:"gemini_dir,omitempty"`
	AntigravityDir string            `yaml:"antigravity_dir" json:"antigravity_dir"`
	ConfigDir      string            `yaml:"config_dir" json:"config_dir"`
	RepoPath       string            `yaml:"repo_path" json:"repo_path"`
	RemoteURL      string            `yaml:"remote_url" json:"remote_url"`
	Branch         string            `yaml:"branch" json:"branch"`
	BackupDir      string            `yaml:"backup_dir" json:"backup_dir"`
	Roots          map[string]string `yaml:"roots" json:"roots"`
	Sync           SyncOptions       `yaml:"sync" json:"sync"`
	ConfigPath     string            `yaml:"-" json:"config_path,omitempty"`
}

var tagNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// NormalizeTags validates, lowercases, trims, and deduplicates machine profile tags.
func NormalizeTags(tags []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, raw := range tags {
		t := strings.ToLower(strings.TrimSpace(raw))
		if t == "" {
			continue
		}
		if !tagNameRe.MatchString(t) {
			return nil, fmt.Errorf("%w: invalid tag %q (use letters, digits, '-' or '_')", ErrInvalidValue, raw)
		}
		if seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out, nil
}

// LocalIgnorePath returns the optional local .agysyncignore path next to config.yaml.
func LocalIgnorePath(cfg *Config) string {
	if cfg == nil || strings.TrimSpace(cfg.ConfigPath) == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(cfg.ConfigPath), ".agysyncignore")
}

// DefaultConfigPath returns the per-OS configuration file path.
func DefaultConfigPath() (string, error) {
	if env := strings.TrimSpace(os.Getenv(EnvConfigPath)); env != "" {
		return env, nil
	}
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(cfgDir, "agysync", "config.yaml"), nil
}

// DefaultDataDir returns the per-OS default location for the local clone of the data repo.
func DefaultDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	switch runtime.GOOS {
	case "windows":
		base := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, "agysync", "data"), nil
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "agysync", "data"), nil
	default:
		base := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
		if base == "" {
			base = filepath.Join(home, ".local", "share")
		}
		return filepath.Join(base, "agysync", "data"), nil
	}
}

// DefaultConfig creates a populated Config with OS-appropriate defaults.
func DefaultConfig() (*Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("resolve user home dir: %w", err)
	}
	dataDir, err := DefaultDataDir()
	if err != nil {
		return nil, err
	}
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		host = runtime.GOOS + "-machine"
	}

	cfg := &Config{
		MachineName:    host,
		Language:       defaultLanguage,
		Color:          defaultColor,
		GeminiDir:      filepath.Join(home, ".gemini"),
		AntigravityDir: filepath.Join(home, ".gemini", "antigravity"),
		ConfigDir:      filepath.Join(home, ".gemini", "config"),
		RepoPath:       dataDir,
		Branch:         defaultBranch,
		BackupDir:      filepath.Join(home, ".gemini", "antigravity-pre-sync-backups"),
		Roots: map[string]string{
			"home": home,
		},
		Sync: SyncOptions{
			IncludeStepOutputs:     false,
			IncludeThinkingInMD:    false,
			MaxFileSizeMB:          40,
			KeepPreSyncBackups:     10,
			IncludeGlobalRules:     BoolPtr(true),
			IncludeGlobalSkills:    BoolPtr(true),
			IncludePluginsManifest: BoolPtr(true),
			IncludeMCPConfig:       BoolPtr(false),
		},
	}
	return cfg, nil
}

// ApplyDefaults fills any unset fields with sensible defaults without overwriting explicit values.
func ApplyDefaults(cfg *Config) error {
	def, err := DefaultConfig()
	if err != nil {
		return err
	}
	if strings.TrimSpace(cfg.MachineName) == "" {
		cfg.MachineName = def.MachineName
	}
	if len(cfg.Tags) > 0 {
		seen := map[string]bool{}
		var norm []string
		for _, t := range cfg.Tags {
			t = strings.ToLower(strings.TrimSpace(t))
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			norm = append(norm, t)
		}
		cfg.Tags = norm
	}
	if strings.TrimSpace(cfg.Language) == "" {
		cfg.Language = def.Language
	}
	if strings.TrimSpace(cfg.Color) == "" {
		cfg.Color = def.Color
	}
	if strings.TrimSpace(cfg.AntigravityDir) == "" {
		cfg.AntigravityDir = def.AntigravityDir
	}
	if strings.TrimSpace(cfg.ConfigDir) == "" {
		cfg.ConfigDir = def.ConfigDir
	}
	if strings.TrimSpace(cfg.GeminiDir) == "" {
		parent := filepath.Dir(filepath.Clean(cfg.ConfigDir))
		if parent != "." && parent != filepath.Clean(cfg.ConfigDir) {
			cfg.GeminiDir = parent
		} else {
			cfg.GeminiDir = def.GeminiDir
		}
	}
	if strings.TrimSpace(cfg.RepoPath) == "" {
		cfg.RepoPath = def.RepoPath
	}
	if strings.TrimSpace(cfg.Branch) == "" {
		cfg.Branch = def.Branch
	}
	if strings.TrimSpace(cfg.BackupDir) == "" {
		cfg.BackupDir = def.BackupDir
	}
	if cfg.Roots == nil {
		cfg.Roots = map[string]string{}
	}
	if cfg.Sync.MaxFileSizeMB <= 0 {
		cfg.Sync.MaxFileSizeMB = def.Sync.MaxFileSizeMB
	}
	if cfg.Sync.KeepPreSyncBackups <= 0 {
		cfg.Sync.KeepPreSyncBackups = def.Sync.KeepPreSyncBackups
	}
	if cfg.Sync.IncludeGlobalRules == nil {
		cfg.Sync.IncludeGlobalRules = BoolPtr(true)
	}
	if cfg.Sync.IncludeGlobalSkills == nil {
		cfg.Sync.IncludeGlobalSkills = BoolPtr(true)
	}
	if cfg.Sync.IncludePluginsManifest == nil {
		cfg.Sync.IncludePluginsManifest = BoolPtr(true)
	}
	if cfg.Sync.IncludeMCPConfig == nil {
		cfg.Sync.IncludeMCPConfig = BoolPtr(false)
	}
	return nil
}

// Load reads and parses a YAML config file and applies defaults for missing fields.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	if err := ApplyDefaults(&cfg); err != nil {
		return nil, err
	}
	cfg.ConfigPath = path
	return &cfg, nil
}

// PeekLanguage reads only the language field from a YAML config file without failing on missing files.
func PeekLanguage(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		Language string `yaml:"language"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return ""
	}
	return strings.TrimSpace(doc.Language)
}

// PeekColor reads only the color field from a YAML config file without failing on missing files.
func PeekColor(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var doc struct {
		Color string `yaml:"color"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return ""
	}
	return strings.TrimSpace(doc.Color)
}

// Save writes cfg to path in YAML format, creating parent directories as needed.
func Save(path string, cfg *Config) error {
	if err := ApplyDefaults(cfg); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write config %q: %w", path, err)
	}
	cfg.ConfigPath = path
	return nil
}

// SuggestRoots inspects <configDir>/projects/*.json to propose portable root mappings
// relative to homeDir (if homeDir is empty, os.UserHomeDir() is used).
func SuggestRoots(configDir, homeDir string) (map[string]string, error) {
	if strings.TrimSpace(homeDir) == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil, fmt.Errorf("resolve user home dir: %w", err)
		}
		homeDir = h
	}
	homeNorm := normalizeSlashPath(homeDir)

	roots := map[string]string{
		"home": filepath.Clean(homeDir),
	}

	projectsDir := filepath.Join(configDir, "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return roots, nil
		}
		return nil, fmt.Errorf("read projects dir %q: %w", projectsDir, err)
	}

	childCounts := map[string]int{}
	childOrig := map[string]string{}

	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(projectsDir, ent.Name()))
		if err != nil {
			continue
		}
		var doc struct {
			ProjectResources struct {
				Resources []map[string]any `json:"resources"`
			} `json:"projectResources"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			continue
		}
		var uris []string
		for _, r := range doc.ProjectResources.Resources {
			if uri, ok := r["folderUri"].(string); ok && uri != "" {
				uris = append(uris, uri)
			}
			keys := make([]string, 0, len(r))
			for k := range r {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				sub, ok := r[k].(map[string]any)
				if !ok {
					continue
				}
				if uri, ok := sub["folderUri"].(string); ok && uri != "" {
					uris = append(uris, uri)
				}
			}
		}
		for _, uri := range uris {
			p, _, ok := pathmap.ParseFileURI(uri)
			if !ok {
				continue
			}
			p = normalizeSlashPath(p)
			rel, under := trimPathPrefix(p, homeNorm)
			if !under || rel == "" {
				continue
			}
			parts := strings.Split(rel, "/")
			if len(parts) < 2 {
				continue
			}
			top := parts[0]
			childCounts[top]++
			if _, exists := childOrig[top]; !exists {
				childOrig[top] = filepath.Join(filepath.Clean(homeDir), top)
			}
		}
	}

	type kv struct {
		dir   string
		count int
	}
	var dirs []kv
	for d, c := range childCounts {
		dirs = append(dirs, kv{dir: d, count: c})
	}
	sort.Slice(dirs, func(i, j int) bool {
		if dirs[i].count != dirs[j].count {
			return dirs[i].count > dirs[j].count
		}
		return dirs[i].dir < dirs[j].dir
	})

	for i, item := range dirs {
		if i >= 6 {
			break
		}
		name := sanitizeRootName(item.dir)
		if name == "" || name == "home" {
			continue
		}
		if _, exists := roots[name]; !exists {
			roots[name] = childOrig[item.dir]
		}
	}
	return roots, nil
}

func normalizeSlashPath(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), `\`, "/")
	if len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':' {
		p = strings.ToUpper(p[:1]) + p[1:]
	}
	if len(p) > 1 && !(len(p) == 3 && isASCIIAlpha(p[0]) && p[1] == ':' && p[2] == '/') {
		p = strings.TrimRight(p, "/")
	}
	return p
}

func trimPathPrefix(p, prefix string) (string, bool) {
	pCmp := p
	prefCmp := prefix
	if (len(p) >= 2 && isASCIIAlpha(p[0]) && p[1] == ':') || (len(prefix) >= 2 && isASCIIAlpha(prefix[0]) && prefix[1] == ':') {
		pCmp = strings.ToLower(p)
		prefCmp = strings.ToLower(prefix)
	}
	if pCmp == prefCmp {
		return "", true
	}
	prefWithSlash := prefCmp
	if !strings.HasSuffix(prefWithSlash, "/") {
		prefWithSlash += "/"
	}
	if strings.HasPrefix(pCmp, prefWithSlash) {
		return strings.TrimPrefix(p[len(prefWithSlash):], "/"), true
	}
	return "", false
}

func sanitizeRootName(s string) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevUnderscore = false
		} else if !prevUnderscore && b.Len() > 0 {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	return strings.Trim(b.String(), "_")
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}
