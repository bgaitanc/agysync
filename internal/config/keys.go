package config

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/bgaitanc/agysync/internal/i18n"
)

// Entry represents a flattened dot-notation configuration key and its formatted value.
type Entry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

var (
	// ErrUnknownKey indicates the requested configuration key does not exist.
	ErrUnknownKey = errors.New("unknown configuration key")
	// ErrInvalidValue indicates a configuration value failed validation.
	ErrInvalidValue = errors.New("invalid configuration value")
	// ErrInvalidRootName indicates a roots.<name> key has an invalid root identifier.
	ErrInvalidRootName = errors.New("invalid root name")
	// ErrRootNotFound indicates the requested roots.<name> entry is not defined.
	ErrRootNotFound = errors.New("root not found")
)

var rootNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func parseRootKey(key string) (name string, isRoot bool, err error) {
	if key == "roots" {
		return "", false, fmt.Errorf("%w: %s", ErrUnknownKey, key)
	}
	if strings.HasPrefix(key, "roots.") {
		name = strings.TrimPrefix(key, "roots.")
		if !rootNameRe.MatchString(name) {
			return name, true, fmt.Errorf("%w: %q", ErrInvalidRootName, name)
		}
		return name, true, nil
	}
	return "", false, nil
}

// NormalizeColorMode validates and normalizes a CLI color mode string (auto, always, never, y, n).
func NormalizeColorMode(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "auto":
		return "auto", true
	case "always", "y":
		return "always", true
	case "never", "n":
		return "never", true
	default:
		return "", false
	}
}

func parseConfigBool(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "true", "1", "yes":
		return true, true
	case "false", "0", "no":
		return false, true
	default:
		return false, false
	}
}

// ListEntries returns all effective configuration entries in deterministic dot-notation order.
func ListEntries(cfg *Config) []Entry {
	entries := []Entry{
		{Key: "machine_name", Value: cfg.MachineName},
		{Key: "tags", Value: strings.Join(cfg.Tags, ",")},
		{Key: "language", Value: cfg.Language},
		{Key: "color", Value: cfg.Color},
		{Key: "gemini_dir", Value: cfg.GeminiDir},
		{Key: "antigravity_dir", Value: cfg.AntigravityDir},
		{Key: "config_dir", Value: cfg.ConfigDir},
		{Key: "repo_path", Value: cfg.RepoPath},
		{Key: "remote_url", Value: cfg.RemoteURL},
		{Key: "branch", Value: cfg.Branch},
		{Key: "backup_dir", Value: cfg.BackupDir},
	}

	rootNames := make([]string, 0, len(cfg.Roots))
	for k := range cfg.Roots {
		rootNames = append(rootNames, k)
	}
	sort.Strings(rootNames)
	for _, name := range rootNames {
		entries = append(entries, Entry{
			Key:   "roots." + name,
			Value: cfg.Roots[name],
		})
	}

	entries = append(entries,
		Entry{Key: "sync.include_step_outputs", Value: strconv.FormatBool(cfg.Sync.IncludeStepOutputs)},
		Entry{Key: "sync.include_thinking_in_md", Value: strconv.FormatBool(cfg.Sync.IncludeThinkingInMD)},
		Entry{Key: "sync.max_file_size_mb", Value: strconv.Itoa(cfg.Sync.MaxFileSizeMB)},
		Entry{Key: "sync.keep_pre_sync_backups", Value: strconv.Itoa(cfg.Sync.KeepPreSyncBackups)},
		Entry{Key: "sync.include_global_rules", Value: strconv.FormatBool(cfg.Sync.GlobalRulesEnabled())},
		Entry{Key: "sync.include_global_skills", Value: strconv.FormatBool(cfg.Sync.GlobalSkillsEnabled())},
		Entry{Key: "sync.include_plugins_manifest", Value: strconv.FormatBool(cfg.Sync.PluginsManifestEnabled())},
		Entry{Key: "sync.include_mcp_config", Value: strconv.FormatBool(cfg.Sync.MCPConfigEnabled())},
	)
	return entries
}

// GetValue returns the formatted value for a dot-notation configuration key.
func GetValue(cfg *Config, key string) (string, error) {
	key = strings.TrimSpace(key)
	if name, isRoot, err := parseRootKey(key); err != nil {
		return "", err
	} else if isRoot {
		val, ok := cfg.Roots[name]
		if !ok {
			return "", fmt.Errorf("%w: %s", ErrRootNotFound, key)
		}
		return val, nil
	}

	switch key {
	case "machine_name":
		return cfg.MachineName, nil
	case "tags":
		return strings.Join(cfg.Tags, ","), nil
	case "language":
		return cfg.Language, nil
	case "color":
		return cfg.Color, nil
	case "gemini_dir":
		return cfg.GeminiDir, nil
	case "antigravity_dir":
		return cfg.AntigravityDir, nil
	case "config_dir":
		return cfg.ConfigDir, nil
	case "repo_path":
		return cfg.RepoPath, nil
	case "remote_url":
		return cfg.RemoteURL, nil
	case "branch":
		return cfg.Branch, nil
	case "backup_dir":
		return cfg.BackupDir, nil
	case "sync.include_step_outputs":
		return strconv.FormatBool(cfg.Sync.IncludeStepOutputs), nil
	case "sync.include_thinking_in_md":
		return strconv.FormatBool(cfg.Sync.IncludeThinkingInMD), nil
	case "sync.max_file_size_mb":
		return strconv.Itoa(cfg.Sync.MaxFileSizeMB), nil
	case "sync.keep_pre_sync_backups":
		return strconv.Itoa(cfg.Sync.KeepPreSyncBackups), nil
	case "sync.include_global_rules":
		return strconv.FormatBool(cfg.Sync.GlobalRulesEnabled()), nil
	case "sync.include_global_skills":
		return strconv.FormatBool(cfg.Sync.GlobalSkillsEnabled()), nil
	case "sync.include_plugins_manifest":
		return strconv.FormatBool(cfg.Sync.PluginsManifestEnabled()), nil
	case "sync.include_mcp_config":
		return strconv.FormatBool(cfg.Sync.MCPConfigEnabled()), nil
	default:
		return "", fmt.Errorf("%w: %s", ErrUnknownKey, key)
	}
}

// SetValue validates and updates a dot-notation configuration key on cfg, returning the normalized value.
func SetValue(cfg *Config, key, rawVal string) (string, error) {
	key = strings.TrimSpace(key)
	val := strings.TrimSpace(rawVal)

	if name, isRoot, err := parseRootKey(key); err != nil {
		return "", err
	} else if isRoot {
		if val == "" {
			return "", fmt.Errorf("%w: path cannot be empty", ErrInvalidValue)
		}
		if cfg.Roots == nil {
			cfg.Roots = map[string]string{}
		}
		cfg.Roots[name] = val
		return val, nil
	}

	switch key {
	case "machine_name", "gemini_dir", "antigravity_dir", "config_dir", "repo_path", "remote_url", "backup_dir":
		if val == "" {
			return "", fmt.Errorf("%w: value cannot be empty", ErrInvalidValue)
		}
		switch key {
		case "machine_name":
			cfg.MachineName = val
		case "gemini_dir":
			cfg.GeminiDir = val
		case "antigravity_dir":
			cfg.AntigravityDir = val
		case "config_dir":
			cfg.ConfigDir = val
		case "repo_path":
			cfg.RepoPath = val
		case "remote_url":
			cfg.RemoteURL = val
		case "backup_dir":
			cfg.BackupDir = val
		}
		return val, nil

	case "branch":
		if val == "" || strings.IndexFunc(val, unicode.IsSpace) >= 0 {
			return "", fmt.Errorf("%w: branch name must be non-empty and contain no whitespace", ErrInvalidValue)
		}
		cfg.Branch = val
		return val, nil

	case "tags":
		if val == "" {
			cfg.Tags = nil
			return "", nil
		}
		norm, err := NormalizeTags(strings.Split(val, ","))
		if err != nil {
			return "", err
		}
		cfg.Tags = norm
		return strings.Join(norm, ","), nil

	case "language":
		loc, ok := i18n.Normalize(val)
		if !ok {
			return "", fmt.Errorf("%w: supported: en, es, auto", ErrInvalidValue)
		}
		cfg.Language = string(loc)
		return string(loc), nil

	case "color":
		mode, ok := NormalizeColorMode(val)
		if !ok {
			return "", fmt.Errorf("%w: supported: auto, always, never", ErrInvalidValue)
		}
		cfg.Color = mode
		return mode, nil

	case "sync.include_step_outputs",
		"sync.include_thinking_in_md",
		"sync.include_global_rules",
		"sync.include_global_skills",
		"sync.include_plugins_manifest",
		"sync.include_mcp_config":
		b, ok := parseConfigBool(val)
		if !ok {
			return "", fmt.Errorf("%w: expected boolean (true/false)", ErrInvalidValue)
		}
		switch key {
		case "sync.include_step_outputs":
			cfg.Sync.IncludeStepOutputs = b
		case "sync.include_thinking_in_md":
			cfg.Sync.IncludeThinkingInMD = b
		case "sync.include_global_rules":
			cfg.Sync.IncludeGlobalRules = BoolPtr(b)
		case "sync.include_global_skills":
			cfg.Sync.IncludeGlobalSkills = BoolPtr(b)
		case "sync.include_plugins_manifest":
			cfg.Sync.IncludePluginsManifest = BoolPtr(b)
		case "sync.include_mcp_config":
			cfg.Sync.IncludeMCPConfig = BoolPtr(b)
		}
		return strconv.FormatBool(b), nil

	case "sync.max_file_size_mb", "sync.keep_pre_sync_backups":
		n, err := strconv.Atoi(val)
		if err != nil || n <= 0 {
			return "", fmt.Errorf("%w: expected positive integer", ErrInvalidValue)
		}
		if key == "sync.max_file_size_mb" {
			cfg.Sync.MaxFileSizeMB = n
		} else {
			cfg.Sync.KeepPreSyncBackups = n
		}
		return strconv.Itoa(n), nil

	default:
		return "", fmt.Errorf("%w: %s", ErrUnknownKey, key)
	}
}

// UnsetValue removes a roots.<name> entry or resets a scalar/sync.* setting to its default value.
func UnsetValue(cfg *Config, key string) (removed bool, newVal string, err error) {
	key = strings.TrimSpace(key)
	if name, isRoot, err := parseRootKey(key); err != nil {
		return false, "", err
	} else if isRoot {
		if _, ok := cfg.Roots[name]; !ok {
			return false, "", fmt.Errorf("%w: %s", ErrRootNotFound, key)
		}
		delete(cfg.Roots, name)
		return true, "", nil
	}

	switch key {
	case "machine_name":
		cfg.MachineName = ""
	case "tags":
		cfg.Tags = nil
	case "language":
		cfg.Language = ""
	case "color":
		cfg.Color = ""
	case "gemini_dir":
		cfg.GeminiDir = ""
	case "antigravity_dir":
		cfg.AntigravityDir = ""
	case "config_dir":
		cfg.ConfigDir = ""
	case "repo_path":
		cfg.RepoPath = ""
	case "remote_url":
		cfg.RemoteURL = ""
	case "branch":
		cfg.Branch = ""
	case "backup_dir":
		cfg.BackupDir = ""
	case "sync.include_step_outputs":
		cfg.Sync.IncludeStepOutputs = false
	case "sync.include_thinking_in_md":
		cfg.Sync.IncludeThinkingInMD = false
	case "sync.max_file_size_mb":
		cfg.Sync.MaxFileSizeMB = 0
	case "sync.keep_pre_sync_backups":
		cfg.Sync.KeepPreSyncBackups = 0
	case "sync.include_global_rules":
		cfg.Sync.IncludeGlobalRules = nil
	case "sync.include_global_skills":
		cfg.Sync.IncludeGlobalSkills = nil
	case "sync.include_plugins_manifest":
		cfg.Sync.IncludePluginsManifest = nil
	case "sync.include_mcp_config":
		cfg.Sync.IncludeMCPConfig = nil
	default:
		return false, "", fmt.Errorf("%w: %s", ErrUnknownKey, key)
	}

	if err := ApplyDefaults(cfg); err != nil {
		return false, "", err
	}
	newVal, err = GetValue(cfg, key)
	return false, newVal, err
}
