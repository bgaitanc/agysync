package customizations

import (
	"time"

	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

const (
	customizationsDirName = "customizations"
	metadataFileName      = "metadata.json"
	pluginsFileName       = "plugins-installed.json"
)

var globalRuleFiles = []string{"GEMINI.md", "AGENTS.md"}

// Options configures how global rules, skills, plugins inventory, and optional mcp_config.json are synchronized.
type Options struct {
	MachineName            string
	GeminiDir              string
	ConfigDir              string
	RepoDir                string
	IncludeRules           bool
	IncludeSkills          bool
	IncludePluginsManifest bool
	IncludeMCPConfig       bool
	MaxFileSizeBytes       int64
	ForceOverwrite         bool
	ForcePush              bool
	Prune                  bool
	PruneIgnored           bool
	Ignore                 *ignore.Matcher
	Tombstones             *tombstones.Store
	Translator             *i18n.Translator
	OnWarning              func(code, message, path string)
}

func (o Options) tr() *i18n.Translator {
	if o.Translator != nil {
		return o.Translator
	}
	return i18n.Default()
}

// ActionKind classifies the pull action for a customization file.
type ActionKind string

const (
	ActionImport         ActionKind = "import"
	ActionUpdate         ActionKind = "update"
	ActionSkipLocalNewer ActionKind = "skip_local_newer"
	ActionSkipUnchanged  ActionKind = "skip_unchanged"
	ActionPrune          ActionKind = "prune"
	ActionPruneIgnored   ActionKind = "prune_ignored"
)

// FileAction describes the planned or executed pull action for one customization file.
type FileAction struct {
	Category  string     `json:"category"`
	RelPath   string     `json:"rel_path"`
	LocalPath string     `json:"local_path"`
	Action    ActionKind `json:"action"`
	Reason    string     `json:"reason"`
}

// PushResult summarizes customization files exported during push.
type PushResult struct {
	RulesExported          int      `json:"rules_exported"`
	SkillFilesExported     int      `json:"skill_files_exported"`
	MCPExported            bool     `json:"mcp_exported"`
	PluginsManifestUpdated bool     `json:"plugins_manifest_updated"`
	SkippedOversized       int      `json:"skipped_oversized"`
	FilteredSkills         int      `json:"filtered_skills"`
	FilteredFiles          int      `json:"filtered_files"`
	PrunedSkills           []string `json:"pruned_skills,omitempty"`
	PrunedFiles            []string `json:"pruned_files,omitempty"`
	PrunedIgnoredSkills    []string `json:"pruned_ignored_skills,omitempty"`
	PrunedIgnoredFiles     []string `json:"pruned_ignored_files,omitempty"`
}

// ChangedCount returns the total number of exported/updated/pruned customization artifacts.
func (r *PushResult) ChangedCount() int {
	if r == nil {
		return 0
	}
	n := r.RulesExported + r.SkillFilesExported + len(r.PrunedSkills) + len(r.PrunedFiles) + len(r.PrunedIgnoredSkills) + len(r.PrunedIgnoredFiles)
	if r.MCPExported {
		n++
	}
	if r.PluginsManifestUpdated {
		n++
	}
	return n
}

// PullResult summarizes customization files imported, updated, pruned, or skipped during pull.
type PullResult struct {
	Actions            []FileAction `json:"actions,omitempty"`
	ImportedCount      int          `json:"imported_count"`
	UpdatedCount       int          `json:"updated_count"`
	PrunedCount        int          `json:"pruned_count"`
	PrunedIgnoredCount int          `json:"pruned_ignored_count"`
	FilteredCount      int          `json:"filtered_count"`
	SkippedCount       int          `json:"skipped_count"`
	CreatedPaths       []string     `json:"created_paths,omitempty"`
}

// StatusResult summarizes local vs repository customization state (read-only).
type StatusResult struct {
	LocalRules         []string `json:"local_rules,omitempty"`
	RepoRules          []string `json:"repo_rules,omitempty"`
	LocalSkills        []string `json:"local_skills,omitempty"`
	RepoSkills         []string `json:"repo_skills,omitempty"`
	PendingPushFiles   int      `json:"pending_push_files"`
	PendingPullFiles   int      `json:"pending_pull_files"`
	PendingPruneSkills int      `json:"pending_prune_skills"`
	PendingPruneFiles  int      `json:"pending_prune_files"`
	FilteredSkills     int      `json:"filtered_skills"`
	FilteredFiles      int      `json:"filtered_files"`
	StaleIgnoredInRepo int      `json:"stale_ignored_in_repo"`
	MCPEnabled         bool     `json:"mcp_enabled"`
	PluginsCount       int      `json:"plugins_count"`
}

// FileMeta records content hash and modification timestamp across Git clones.
type FileMeta struct {
	UpdatedAt time.Time `json:"updated_at"`
	SHA256    string    `json:"sha256"`
	Machine   string    `json:"machine,omitempty"`
}

// MetadataStore holds tracked metadata for files inside customizations/.
type MetadataStore struct {
	Files map[string]FileMeta `json:"files"`
}

// PluginEntry describes a single installed plugin in the read-only inventory.
type PluginEntry struct {
	Name        string `json:"name"`
	CatalogID   string `json:"catalog_id,omitempty"`
	Marketplace string `json:"marketplace,omitempty"`
	Version     string `json:"version,omitempty"`
	Enabled     bool   `json:"enabled"`
	InstalledAt string `json:"installed_at,omitempty"`
	Description string `json:"description,omitempty"`
}

// PluginsManifest stores per-machine read-only plugin inventories.
type PluginsManifest struct {
	FormatVersion int                      `json:"format_version"`
	Machines      map[string][]PluginEntry `json:"machines"`
}
