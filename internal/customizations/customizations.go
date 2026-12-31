package customizations

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
	Category  string
	RelPath   string
	LocalPath string
	Action    ActionKind
	Reason    string
}

// PushResult summarizes customization files exported during push.
type PushResult struct {
	RulesExported          int
	SkillFilesExported     int
	MCPExported            bool
	PluginsManifestUpdated bool
	SkippedOversized       int
	FilteredSkills         int
	FilteredFiles          int
	PrunedSkills           []string
	PrunedFiles            []string
	PrunedIgnoredSkills    []string
	PrunedIgnoredFiles     []string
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
	Actions            []FileAction
	ImportedCount      int
	UpdatedCount       int
	PrunedCount        int
	PrunedIgnoredCount int
	FilteredCount      int
	SkippedCount       int
	CreatedPaths       []string
}

// StatusResult summarizes local vs repository customization state (read-only).
type StatusResult struct {
	LocalRules         []string
	RepoRules          []string
	LocalSkills        []string
	RepoSkills         []string
	PendingPushFiles   int
	PendingPullFiles   int
	PendingPruneSkills int
	PendingPruneFiles  int
	FilteredSkills     int
	FilteredFiles      int
	StaleIgnoredInRepo int
	MCPEnabled         bool
	PluginsCount       int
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

// Push exports enabled local rules, skills, optional mcp_config.json, and plugins-installed.json
// to <RepoDir>/customizations/ without deleting skills belonging to other machines unless Prune is set.
func Push(opts Options, pretend bool, errOut io.Writer) (*PushResult, error) {
	res := &PushResult{}
	custDir := filepath.Join(opts.RepoDir, customizationsDirName)
	now := time.Now().UTC()

	metaPath := filepath.Join(custDir, metadataFileName)
	meta, origMetaBytes := loadMetadata(metaPath)

	if opts.IncludeRules && opts.GeminiDir != "" {
		for _, name := range globalRuleFiles {
			src := filepath.Join(opts.GeminiDir, name)
			relKey := "rules/" + name
			dst := filepath.Join(custDir, "rules", name)
			ignoreAct := matchFileAction(opts.Ignore, relKey)
			if opts.PruneIgnored && ignoreAct == ignore.ActionIgnore && fileExists(dst) {
				res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, relKey)
				if !pretend {
					if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
						return nil, err
					}
					delete(meta.Files, relKey)
				}
				continue
			}
			if ignoreAct != ignore.ActionInclude {
				if fileExists(src) {
					res.FilteredFiles++
				}
				continue
			}
			if !fileExists(src) {
				if opts.Prune && fileExists(dst) {
					res.PrunedFiles = append(res.PrunedFiles, relKey)
					if !pretend {
						if err := os.Remove(dst); err != nil && !os.IsNotExist(err) {
							return nil, err
						}
						delete(meta.Files, relKey)
						if opts.Tombstones != nil {
							opts.Tombstones.Customizations[relKey] = tombstones.FileEntry{
								DeletedAt: now,
								Machine:   opts.MachineName,
							}
						}
					}
				}
				continue
			}
			changed, oversized, err := syncFileToRepo(src, dst, relKey, opts, &meta, pretend, errOut)
			if err != nil {
				return nil, err
			}
			if oversized {
				res.SkippedOversized++
				continue
			}
			if changed {
				res.RulesExported++
			}
		}
	}

	if opts.IncludeSkills && opts.ConfigDir != "" {
		skillsJSON := filepath.Join(opts.ConfigDir, "skills.json")
		repoSkillsJSON := filepath.Join(custDir, "skills", "skills.json")
		skillsJSONAct := matchFileAction(opts.Ignore, "skills/skills.json")
		if opts.PruneIgnored && skillsJSONAct == ignore.ActionIgnore && fileExists(repoSkillsJSON) {
			relKey := "skills/skills.json"
			res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, relKey)
			if !pretend {
				if err := os.Remove(repoSkillsJSON); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				delete(meta.Files, relKey)
			}
		} else if skillsJSONAct != ignore.ActionInclude {
			if fileExists(skillsJSON) {
				res.FilteredFiles++
			}
		} else if fileExists(skillsJSON) {
			changed, oversized, err := syncFileToRepo(
				skillsJSON,
				repoSkillsJSON,
				"skills/skills.json",
				opts, &meta, pretend, errOut,
			)
			if err != nil {
				return nil, err
			}
			if oversized {
				res.SkippedOversized++
			} else if changed {
				res.SkillFilesExported++
			}
		} else if opts.Prune && fileExists(repoSkillsJSON) {
			relKey := "skills/skills.json"
			res.PrunedFiles = append(res.PrunedFiles, relKey)
			if !pretend {
				if err := os.Remove(repoSkillsJSON); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				delete(meta.Files, relKey)
				if opts.Tombstones != nil {
					opts.Tombstones.Customizations[relKey] = tombstones.FileEntry{
						DeletedAt: now,
						Machine:   opts.MachineName,
					}
				}
			}
		}

		localSkillsDir := filepath.Join(opts.ConfigDir, "skills")
		localSkillSet := map[string]struct{}{}
		if entries, err := os.ReadDir(localSkillsDir); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 || shouldSkipSkillEntry(ent.Name(), true) {
					continue
				}
				skillName := ent.Name()
				localSkillSet[skillName] = struct{}{}
				srcSkill := filepath.Join(localSkillsDir, skillName)
				dstSkill := filepath.Join(custDir, "skills", skillName)

				if matchSkillAction(opts.Ignore, skillName) != ignore.ActionInclude {
					res.FilteredSkills++
					continue
				}

				// Zombie protection for entire tombstoned skill folder.
				if opts.Tombstones != nil {
					if tomb, ok := opts.Tombstones.Skills[skillName]; ok {
						newest := newestDirMTime(srcSkill)
						if !opts.ForcePush && !tomb.DeletedAt.IsZero() && !newest.After(tomb.DeletedAt) {
							continue
						}
						if !pretend {
							delete(opts.Tombstones.Skills, skillName)
						}
					}
				}

				keep := map[string]struct{}{}
				walkErr := filepath.WalkDir(srcSkill, func(p string, d os.DirEntry, wErr error) error {
					if wErr != nil || p == srcSkill {
						return wErr
					}
					if d.Type()&os.ModeSymlink != 0 {
						return nil
					}
					if shouldSkipSkillEntry(d.Name(), d.IsDir()) {
						if d.IsDir() {
							return filepath.SkipDir
						}
						return nil
					}
					if d.IsDir() {
						return nil
					}
					rel, err := filepath.Rel(srcSkill, p)
					if err != nil {
						return err
					}
					relSlash := filepath.ToSlash(rel)
					relKey := "skills/" + skillName + "/" + relSlash
					fileAct := matchFileAction(opts.Ignore, relKey)
					if fileAct != ignore.ActionInclude {
						res.FilteredFiles++
						// Keep in map so non-prune-ignored stale cleanup does not touch out_of_scope files.
						if fileAct == ignore.ActionOutOfScope {
							keep[relSlash] = struct{}{}
						}
						return nil
					}
					keep[relSlash] = struct{}{}

					changed, oversized, err := syncFileToRepo(p, filepath.Join(dstSkill, rel), relKey, opts, &meta, pretend, errOut)
					if err != nil {
						return err
					}
					if oversized {
						res.SkippedOversized++
					} else if changed {
						res.SkillFilesExported++
					}
					return nil
				})
				if walkErr != nil {
					return nil, fmt.Errorf("walk skill %q: %w", skillName, walkErr)
				}

				if dirExists(dstSkill) {
					staleKeys := pruneStaleSkillFiles(dstSkill, skillName, keep, &meta, opts.Ignore, opts.PruneIgnored, pretend)
					for _, rk := range staleKeys {
						if opts.PruneIgnored && matchFileAction(opts.Ignore, rk) == ignore.ActionIgnore {
							res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, rk)
							continue
						}
						if opts.Prune && matchFileAction(opts.Ignore, rk) == ignore.ActionInclude {
							res.PrunedFiles = append(res.PrunedFiles, rk)
							if !pretend && opts.Tombstones != nil {
								opts.Tombstones.Customizations[rk] = tombstones.FileEntry{
									DeletedAt: now,
									Machine:   opts.MachineName,
								}
							}
						}
					}
				}
			}
		}

		// Check repo skills for push --prune and push --prune-ignored.
		if opts.Prune || (opts.PruneIgnored && opts.Ignore != nil) {
			repoSkillsDir := filepath.Join(custDir, "skills")
			if repoEntries, err := os.ReadDir(repoSkillsDir); err == nil {
				for _, ent := range repoEntries {
					if !ent.IsDir() || shouldSkipSkillEntry(ent.Name(), true) {
						continue
					}
					skillName := ent.Name()
					skillAct := matchSkillAction(opts.Ignore, skillName)
					repoSkillPath := filepath.Join(repoSkillsDir, skillName)

					if opts.PruneIgnored && skillAct == ignore.ActionIgnore {
						res.PrunedIgnoredSkills = append(res.PrunedIgnoredSkills, skillName)
						if !pretend {
							if err := os.RemoveAll(repoSkillPath); err != nil {
								return nil, err
							}
							prefix := "skills/" + skillName + "/"
							for k := range meta.Files {
								if strings.HasPrefix(k, prefix) {
									delete(meta.Files, k)
								}
							}
						}
						continue
					}

					// Also prune individual [ignore] files inside an included repo skill.
					if opts.PruneIgnored && skillAct == ignore.ActionInclude {
						_ = filepath.WalkDir(repoSkillPath, func(p string, d os.DirEntry, wErr error) error {
							if wErr != nil || p == repoSkillPath || d.IsDir() {
								return wErr
							}
							rel, rErr := filepath.Rel(repoSkillPath, p)
							if rErr != nil {
								return nil
							}
							rk := "skills/" + skillName + "/" + filepath.ToSlash(rel)
							if matchFileAction(opts.Ignore, rk) == ignore.ActionIgnore {
								res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, rk)
								if !pretend {
									if err := os.Remove(p); err == nil {
										delete(meta.Files, rk)
									}
									cleanupEmptySkillParents(filepath.Dir(p), repoSkillPath)
								}
							}
							return nil
						})
					}

					if !opts.Prune {
						continue
					}
					if skillAct != ignore.ActionInclude {
						continue
					}
					if _, exists := localSkillSet[skillName]; exists {
						continue
					}
					res.PrunedSkills = append(res.PrunedSkills, skillName)
					if !pretend {
						if err := os.RemoveAll(repoSkillPath); err != nil {
							return nil, err
						}
						prefix := "skills/" + skillName + "/"
						for k := range meta.Files {
							if strings.HasPrefix(k, prefix) {
								delete(meta.Files, k)
							}
						}
						if opts.Tombstones != nil {
							for k := range opts.Tombstones.Customizations {
								if strings.HasPrefix(k, prefix) {
									delete(opts.Tombstones.Customizations, k)
								}
							}
							opts.Tombstones.Skills[skillName] = tombstones.SkillEntry{
								DeletedAt: now,
								Machine:   opts.MachineName,
							}
						}
					}
				}
			}
		}
	}

	if opts.IncludeMCPConfig && opts.ConfigDir != "" {
		mcpSrc := filepath.Join(opts.ConfigDir, "mcp_config.json")
		mcpDst := filepath.Join(custDir, "mcp_config.json")
		mcpAct := matchFileAction(opts.Ignore, "mcp_config.json")
		if opts.PruneIgnored && mcpAct == ignore.ActionIgnore && fileExists(mcpDst) {
			res.PrunedIgnoredFiles = append(res.PrunedIgnoredFiles, "mcp_config.json")
			if !pretend {
				if err := os.Remove(mcpDst); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				delete(meta.Files, "mcp_config.json")
			}
		} else if mcpAct != ignore.ActionInclude {
			if fileExists(mcpSrc) {
				res.FilteredFiles++
			}
		} else if fileExists(mcpSrc) {
			changed, oversized, err := syncFileToRepo(
				mcpSrc,
				mcpDst,
				"mcp_config.json",
				opts, &meta, pretend, errOut,
			)
			if err != nil {
				return nil, err
			}
			if oversized {
				res.SkippedOversized++
			} else if changed {
				res.MCPExported = true
			}
		} else if opts.Prune && fileExists(mcpDst) {
			res.PrunedFiles = append(res.PrunedFiles, "mcp_config.json")
			if !pretend {
				if err := os.Remove(mcpDst); err != nil && !os.IsNotExist(err) {
					return nil, err
				}
				delete(meta.Files, "mcp_config.json")
				if opts.Tombstones != nil {
					opts.Tombstones.Customizations["mcp_config.json"] = tombstones.FileEntry{
						DeletedAt: now,
						Machine:   opts.MachineName,
					}
				}
			}
		}
	}

	sort.Strings(res.PrunedSkills)
	sort.Strings(res.PrunedFiles)
	sort.Strings(res.PrunedIgnoredSkills)
	res.PrunedIgnoredFiles = dedupeSorted(res.PrunedIgnoredFiles)

	if opts.IncludePluginsManifest && opts.ConfigDir != "" {
		updated, err := updatePluginsManifest(opts.ConfigDir, filepath.Join(custDir, pluginsFileName), opts.MachineName, pretend)
		if err != nil {
			return nil, err
		}
		res.PluginsManifestUpdated = updated
	}

	if !pretend {
		newMetaBytes, err := marshalPretty(meta)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(origMetaBytes, newMetaBytes) {
			if err := atomicWriteBytes(metaPath, newMetaBytes, 0o644); err != nil {
				return nil, err
			}
		}
	}

	return res, nil
}

// Pull additively imports rules, skills, and (if enabled) mcp_config.json from <RepoDir>/customizations/
// into local directories, preserving newer local files unless ForceOverwrite is true, and optionally
// pruning tombstoned skills/files when opts.Prune is true.
func Pull(opts Options, pretend bool) (*PullResult, error) {
	res := &PullResult{}
	custDir := filepath.Join(opts.RepoDir, customizationsDirName)

	if dirExists(custDir) {
		meta, _ := loadMetadata(filepath.Join(custDir, metadataFileName))
		candidates := collectPullCandidates(custDir, opts)
		trackedNewDirs := map[string]bool{}

		for _, cand := range candidates {
			if matchFileAction(opts.Ignore, cand.relKey) != ignore.ActionInclude {
				res.FilteredCount++
				continue
			}
			repoData, repoSum, repoMTime, err := readFileDigestAndTime(cand.repoPath)
			if err != nil {
				return nil, err
			}
			remoteTime := repoMTime
			if m, ok := meta.Files[cand.relKey]; ok && !m.UpdatedAt.IsZero() {
				remoteTime = m.UpdatedAt
			}

			action, reason := classifyLocalFile(cand.localPath, repoSum, remoteTime, opts.ForceOverwrite, opts.tr())
			res.Actions = append(res.Actions, FileAction{
				Category:  cand.category,
				RelPath:   cand.relKey,
				LocalPath: cand.localPath,
				Action:    action,
				Reason:    reason,
			})

			switch action {
			case ActionImport:
				res.ImportedCount++
			case ActionUpdate:
				res.UpdatedCount++
			default:
				res.SkippedCount++
				continue
			}

			if pretend {
				continue
			}

			// Record created path for restore-backup before writing.
			if action == ActionImport {
				if cand.skillRootDir != "" {
					if _, tracked := trackedNewDirs[cand.skillRootDir]; !tracked {
						dirExisted := dirExists(cand.skillRootDir)
						trackedNewDirs[cand.skillRootDir] = dirExisted
						if !dirExisted {
							res.CreatedPaths = append(res.CreatedPaths, cand.skillRootDir)
						}
					}
					if trackedNewDirs[cand.skillRootDir] {
						res.CreatedPaths = append(res.CreatedPaths, cand.localPath)
					}
				} else {
					res.CreatedPaths = append(res.CreatedPaths, cand.localPath)
				}
			}

			if err := atomicWriteBytes(cand.localPath, repoData, 0o644); err != nil {
				return nil, fmt.Errorf("write customization %q: %w", cand.localPath, err)
			}
			if !remoteTime.IsZero() {
				_ = os.Chtimes(cand.localPath, remoteTime, remoteTime)
			}
		}
	}

	if opts.Prune && opts.Tombstones != nil {
		prunedSkills := map[string]bool{}

		if opts.IncludeSkills && opts.ConfigDir != "" && len(opts.Tombstones.Skills) > 0 {
			skillNames := make([]string, 0, len(opts.Tombstones.Skills))
			for name := range opts.Tombstones.Skills {
				skillNames = append(skillNames, name)
			}
			sort.Strings(skillNames)

			for _, skillName := range skillNames {
				if !tombstones.IsSafeSingleSegment(skillName) {
					continue
				}
				tomb := opts.Tombstones.Skills[skillName]
				localSkill := filepath.Join(opts.ConfigDir, "skills", skillName)
				if !dirExists(localSkill) {
					continue
				}
				newest := newestDirMTime(localSkill)
				if !opts.ForceOverwrite && !tomb.DeletedAt.IsZero() && newest.After(tomb.DeletedAt) {
					res.Actions = append(res.Actions, FileAction{
						Category:  "skill",
						RelPath:   "skills/" + skillName,
						LocalPath: localSkill,
						Action:    ActionSkipLocalNewer,
						Reason:    opts.tr().T(i18n.KeyCustReasonLocalNewer),
					})
					res.SkippedCount++
					continue
				}

				res.Actions = append(res.Actions, FileAction{
					Category:  "skill",
					RelPath:   "skills/" + skillName,
					LocalPath: localSkill,
					Action:    ActionPrune,
					Reason:    opts.tr().T(i18n.KeyCustReasonPruned),
				})
				res.PrunedCount++
				prunedSkills[skillName] = true
				if !pretend {
					if err := os.RemoveAll(localSkill); err != nil {
						return nil, fmt.Errorf("remove pruned skill %q: %w", localSkill, err)
					}
				}
			}
		}

		if len(opts.Tombstones.Customizations) > 0 {
			relKeys := make([]string, 0, len(opts.Tombstones.Customizations))
			for rk := range opts.Tombstones.Customizations {
				relKeys = append(relKeys, rk)
			}
			sort.Strings(relKeys)

			for _, relKey := range relKeys {
				category, localPath, skillName, skillRootDir, enabled := resolveTombstoneFile(relKey, opts)
				if !enabled {
					continue
				}
				if skillName != "" && prunedSkills[skillName] {
					continue
				}
				if !fileExists(localPath) {
					continue
				}
				tomb := opts.Tombstones.Customizations[relKey]
				if st, err := os.Stat(localPath); err == nil {
					if !opts.ForceOverwrite && !tomb.DeletedAt.IsZero() && st.ModTime().UTC().After(tomb.DeletedAt) {
						res.Actions = append(res.Actions, FileAction{
							Category:  category,
							RelPath:   relKey,
							LocalPath: localPath,
							Action:    ActionSkipLocalNewer,
							Reason:    opts.tr().T(i18n.KeyCustReasonLocalNewer),
						})
						res.SkippedCount++
						continue
					}
				}

				res.Actions = append(res.Actions, FileAction{
					Category:  category,
					RelPath:   relKey,
					LocalPath: localPath,
					Action:    ActionPrune,
					Reason:    opts.tr().T(i18n.KeyCustReasonPruned),
				})
				res.PrunedCount++
				if !pretend {
					if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
						return nil, fmt.Errorf("remove pruned customization %q: %w", localPath, err)
					}
					if skillRootDir != "" {
						cleanupEmptySkillParents(filepath.Dir(localPath), skillRootDir)
					}
				}
			}
		}
	}

	if opts.PruneIgnored && opts.Ignore != nil {
		// pull --prune-ignored removes ONLY out_of_scope local copies (never [ignore] items).
		prunedSkills := map[string]bool{}
		if opts.IncludeRules && opts.GeminiDir != "" {
			for _, name := range globalRuleFiles {
				relKey := "rules/" + name
				localPath := filepath.Join(opts.GeminiDir, name)
				if fileExists(localPath) && matchFileAction(opts.Ignore, relKey) == ignore.ActionOutOfScope {
					res.Actions = append(res.Actions, FileAction{
						Category:  "rule",
						RelPath:   relKey,
						LocalPath: localPath,
						Action:    ActionPruneIgnored,
						Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
					})
					res.PrunedIgnoredCount++
					if !pretend {
						if err := os.Remove(localPath); err != nil && !os.IsNotExist(err) {
							return nil, fmt.Errorf("remove out-of-scope rule %q: %w", localPath, err)
						}
					}
				}
			}
		}
		if opts.IncludeSkills && opts.ConfigDir != "" {
			skillsJSON := filepath.Join(opts.ConfigDir, "skills.json")
			if fileExists(skillsJSON) && matchFileAction(opts.Ignore, "skills/skills.json") == ignore.ActionOutOfScope {
				res.Actions = append(res.Actions, FileAction{
					Category:  "skill",
					RelPath:   "skills/skills.json",
					LocalPath: skillsJSON,
					Action:    ActionPruneIgnored,
					Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
				})
				res.PrunedIgnoredCount++
				if !pretend {
					if err := os.Remove(skillsJSON); err != nil && !os.IsNotExist(err) {
						return nil, fmt.Errorf("remove out-of-scope skills.json: %w", err)
					}
				}
			}
			localSkillsDir := filepath.Join(opts.ConfigDir, "skills")
			if entries, err := os.ReadDir(localSkillsDir); err == nil {
				for _, ent := range entries {
					if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 || shouldSkipSkillEntry(ent.Name(), true) {
						continue
					}
					skillName := ent.Name()
					localSkill := filepath.Join(localSkillsDir, skillName)
					if matchSkillAction(opts.Ignore, skillName) == ignore.ActionOutOfScope {
						res.Actions = append(res.Actions, FileAction{
							Category:  "skill",
							RelPath:   "skills/" + skillName,
							LocalPath: localSkill,
							Action:    ActionPruneIgnored,
							Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
						})
						res.PrunedIgnoredCount++
						prunedSkills[skillName] = true
						if !pretend {
							if err := os.RemoveAll(localSkill); err != nil {
								return nil, fmt.Errorf("remove out-of-scope skill %q: %w", localSkill, err)
							}
						}
						continue
					}
					if !prunedSkills[skillName] {
						_ = filepath.WalkDir(localSkill, func(p string, d os.DirEntry, wErr error) error {
							if wErr != nil || p == localSkill || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
								return wErr
							}
							if shouldSkipSkillEntry(d.Name(), false) {
								return nil
							}
							rel, rErr := filepath.Rel(localSkill, p)
							if rErr != nil {
								return nil
							}
							relKey := "skills/" + skillName + "/" + filepath.ToSlash(rel)
							if matchFileAction(opts.Ignore, relKey) == ignore.ActionOutOfScope {
								res.Actions = append(res.Actions, FileAction{
									Category:  "skill",
									RelPath:   relKey,
									LocalPath: p,
									Action:    ActionPruneIgnored,
									Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
								})
								res.PrunedIgnoredCount++
								if !pretend {
									if err := os.Remove(p); err == nil {
										cleanupEmptySkillParents(filepath.Dir(p), localSkill)
									}
								}
							}
							return nil
						})
					}
				}
			}
		}
		if opts.IncludeMCPConfig && opts.ConfigDir != "" {
			mcpLocal := filepath.Join(opts.ConfigDir, "mcp_config.json")
			if fileExists(mcpLocal) && matchFileAction(opts.Ignore, "mcp_config.json") == ignore.ActionOutOfScope {
				res.Actions = append(res.Actions, FileAction{
					Category:  "mcp",
					RelPath:   "mcp_config.json",
					LocalPath: mcpLocal,
					Action:    ActionPruneIgnored,
					Reason:    opts.tr().T(i18n.KeyIgnoreActionOutOfScope),
				})
				res.PrunedIgnoredCount++
				if !pretend {
					if err := os.Remove(mcpLocal); err != nil && !os.IsNotExist(err) {
						return nil, fmt.Errorf("remove out-of-scope mcp_config.json: %w", err)
					}
				}
			}
		}
	}

	return res, nil
}

// Status reports read-only local vs repository customization summary.
func Status(opts Options) (*StatusResult, error) {
	st := &StatusResult{
		MCPEnabled: opts.IncludeMCPConfig,
	}
	custDir := filepath.Join(opts.RepoDir, customizationsDirName)

	if opts.GeminiDir != "" {
		for _, name := range globalRuleFiles {
			if fileExists(filepath.Join(opts.GeminiDir, name)) {
				st.LocalRules = append(st.LocalRules, name)
			}
			if fileExists(filepath.Join(custDir, "rules", name)) {
				st.RepoRules = append(st.RepoRules, name)
			}
		}
	}
	if opts.ConfigDir != "" {
		st.LocalSkills = listSkillDirs(filepath.Join(opts.ConfigDir, "skills"))
		st.RepoSkills = listSkillDirs(filepath.Join(custDir, "skills"))
		if entries, err := collectLocalPlugins(opts.ConfigDir); err == nil {
			st.PluginsCount = len(entries)
		}
	}

	pushOpts := opts
	pushOpts.Prune = false
	pushOpts.PruneIgnored = false
	if pushRep, err := Push(pushOpts, true, nil); err == nil {
		st.PendingPushFiles = pushRep.ChangedCount()
		st.FilteredSkills = pushRep.FilteredSkills
		st.FilteredFiles = pushRep.FilteredFiles
	}

	pullOpts := opts
	pullOpts.Prune = false
	pullOpts.PruneIgnored = false
	if pullRep, err := Pull(pullOpts, true); err == nil {
		st.PendingPullFiles = pullRep.ImportedCount + pullRep.UpdatedCount
	}

	if opts.Ignore != nil && opts.Ignore.HasRules() && dirExists(custDir) {
		for _, cand := range collectPullCandidates(custDir, opts) {
			if matchFileAction(opts.Ignore, cand.relKey) == ignore.ActionIgnore {
				st.StaleIgnoredInRepo++
			}
		}
	}

	if opts.Tombstones != nil {
		pruneOpts := opts
		pruneOpts.Prune = true
		if pruneRep, err := Pull(pruneOpts, true); err == nil {
			for _, act := range pruneRep.Actions {
				if act.Action != ActionPrune {
					continue
				}
				if act.Category == "skill" && strings.Count(act.RelPath, "/") == 1 && act.RelPath != "skills/skills.json" {
					st.PendingPruneSkills++
				} else {
					st.PendingPruneFiles++
				}
			}
		}
	}
	return st, nil
}

type pullCandidate struct {
	category     string
	relKey       string
	repoPath     string
	localPath    string
	skillRootDir string
}

func collectPullCandidates(custDir string, opts Options) []pullCandidate {
	var out []pullCandidate

	if opts.IncludeRules && opts.GeminiDir != "" {
		for _, name := range globalRuleFiles {
			p := filepath.Join(custDir, "rules", name)
			if fileExists(p) {
				out = append(out, pullCandidate{
					category:  "rule",
					relKey:    "rules/" + name,
					repoPath:  p,
					localPath: filepath.Join(opts.GeminiDir, name),
				})
			}
		}
	}

	if opts.IncludeSkills && opts.ConfigDir != "" {
		repoSkillsDir := filepath.Join(custDir, "skills")
		localSkillsDir := filepath.Join(opts.ConfigDir, "skills")

		skillsJSON := filepath.Join(repoSkillsDir, "skills.json")
		if fileExists(skillsJSON) {
			out = append(out, pullCandidate{
				category:  "skill",
				relKey:    "skills/skills.json",
				repoPath:  skillsJSON,
				localPath: filepath.Join(opts.ConfigDir, "skills.json"),
			})
		}

		if entries, err := os.ReadDir(repoSkillsDir); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() || shouldSkipSkillEntry(ent.Name(), true) {
					continue
				}
				skillName := ent.Name()
				repoSkill := filepath.Join(repoSkillsDir, skillName)
				localSkill := filepath.Join(localSkillsDir, skillName)

				_ = filepath.WalkDir(repoSkill, func(p string, d os.DirEntry, wErr error) error {
					if wErr != nil || p == repoSkill || d.IsDir() {
						return wErr
					}
					if d.Type()&os.ModeSymlink != 0 || shouldSkipSkillEntry(d.Name(), false) {
						return nil
					}
					rel, err := filepath.Rel(repoSkill, p)
					if err != nil {
						return nil
					}
					out = append(out, pullCandidate{
						category:     "skill",
						relKey:       "skills/" + skillName + "/" + filepath.ToSlash(rel),
						repoPath:     p,
						localPath:    filepath.Join(localSkill, rel),
						skillRootDir: localSkill,
					})
					return nil
				})
			}
		}
	}

	if opts.IncludeMCPConfig && opts.ConfigDir != "" {
		mcpRepo := filepath.Join(custDir, "mcp_config.json")
		if fileExists(mcpRepo) {
			out = append(out, pullCandidate{
				category:  "mcp",
				relKey:    "mcp_config.json",
				repoPath:  mcpRepo,
				localPath: filepath.Join(opts.ConfigDir, "mcp_config.json"),
			})
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].relKey < out[j].relKey })
	return out
}

func syncFileToRepo(src, dst, relKey string, opts Options, meta *MetadataStore, pretend bool, errOut io.Writer) (changed bool, oversized bool, err error) {
	info, err := os.Stat(src)
	if err != nil {
		return false, false, err
	}

	if opts.Tombstones != nil {
		if tomb, ok := opts.Tombstones.Customizations[relKey]; ok {
			if !opts.ForcePush && !tomb.DeletedAt.IsZero() && !info.ModTime().UTC().After(tomb.DeletedAt) {
				return false, false, nil
			}
			if !pretend {
				delete(opts.Tombstones.Customizations, relKey)
			}
		}
	}

	if opts.MaxFileSizeBytes > 0 && info.Size() > opts.MaxFileSizeBytes {
		if errOut != nil {
			fmt.Fprintln(errOut, opts.tr().T(i18n.KeyCustSkippedOversized, float64(info.Size())/(1024*1024), src))
		}
		return false, true, nil
	}

	srcData, err := os.ReadFile(src)
	if err != nil {
		return false, false, err
	}
	sum := sha256Hex(srcData)

	if dstData, err := os.ReadFile(dst); err == nil && sha256Hex(dstData) == sum {
		return false, false, nil
	}

	if !pretend {
		if err := atomicWriteBytes(dst, srcData, 0o644); err != nil {
			return false, false, err
		}
		meta.Files[relKey] = FileMeta{
			UpdatedAt: info.ModTime().UTC(),
			SHA256:    sum,
			Machine:   opts.MachineName,
		}
	}
	return true, false, nil
}

func pruneStaleSkillFiles(dstSkill, skillName string, keep map[string]struct{}, meta *MetadataStore, matcher *ignore.Matcher, pruneIgnored, pretend bool) []string {
	var staleKeys []string
	var dirs []string
	_ = filepath.WalkDir(dstSkill, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dstSkill {
			return nil
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		rel, rErr := filepath.Rel(dstSkill, p)
		if rErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if _, ok := keep[relSlash]; !ok {
			relKey := "skills/" + skillName + "/" + relSlash
			act := matchFileAction(matcher, relKey)
			if act == ignore.ActionOutOfScope {
				return nil
			}
			if act == ignore.ActionIgnore && !pruneIgnored {
				return nil
			}
			staleKeys = append(staleKeys, relKey)
			if !pretend {
				if os.Remove(p) == nil {
					delete(meta.Files, relKey)
				}
			}
		}
		return nil
	})
	if !pretend {
		for i := len(dirs) - 1; i >= 0; i-- {
			_ = os.Remove(dirs[i])
		}
	}
	sort.Strings(staleKeys)
	return staleKeys
}

func matchSkillAction(m *ignore.Matcher, skillName string) ignore.Action {
	if m == nil {
		return ignore.ActionInclude
	}
	return m.MatchSkill(skillName).Action
}

func matchFileAction(m *ignore.Matcher, relKey string) ignore.Action {
	if m == nil {
		return ignore.ActionInclude
	}
	return m.MatchFile(relKey).Action
}

func dedupeSorted(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	sort.Strings(in)
	out := in[:0]
	for _, s := range in {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

// ListRepoCustomizationKeys returns the sorted relative keys of customization files present in the repo.
func ListRepoCustomizationKeys(repoDir string, opts Options) []string {
	opts.RepoDir = repoDir
	cands := collectPullCandidates(filepath.Join(repoDir, customizationsDirName), opts)
	out := make([]string, 0, len(cands))
	for _, c := range cands {
		out = append(out, c.relKey)
	}
	return out
}

func newestDirMTime(dir string) time.Time {
	var newest time.Time
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if shouldSkipSkillEntry(d.Name(), d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if info, sErr := d.Info(); sErr == nil {
			mt := info.ModTime().UTC()
			if mt.After(newest) {
				newest = mt
			}
		}
		return nil
	})
	if newest.IsZero() {
		if st, err := os.Stat(dir); err == nil {
			newest = st.ModTime().UTC()
		}
	}
	return newest
}

func resolveTombstoneFile(relKey string, opts Options) (category, localPath, skillName, skillRootDir string, enabled bool) {
	if !tombstones.IsSafeRelSlashPath(relKey) {
		return "", "", "", "", false
	}
	if strings.HasPrefix(relKey, "rules/") {
		name := strings.TrimPrefix(relKey, "rules/")
		for _, allowed := range globalRuleFiles {
			if name == allowed {
				return "rule", filepath.Join(opts.GeminiDir, name), "", "", opts.IncludeRules && opts.GeminiDir != ""
			}
		}
		return "", "", "", "", false
	}
	if relKey == "skills/skills.json" {
		return "skill", filepath.Join(opts.ConfigDir, "skills.json"), "", "", opts.IncludeSkills && opts.ConfigDir != ""
	}
	if strings.HasPrefix(relKey, "skills/") {
		rest := strings.TrimPrefix(relKey, "skills/")
		sname, sub, ok := strings.Cut(rest, "/")
		if !ok || !tombstones.IsSafeSingleSegment(sname) || !tombstones.IsSafeRelSlashPath(sub) || shouldSkipSkillEntry(sname, true) {
			return "", "", "", "", false
		}
		root := filepath.Join(opts.ConfigDir, "skills", sname)
		return "skill", filepath.Join(root, filepath.FromSlash(sub)), sname, root, opts.IncludeSkills && opts.ConfigDir != ""
	}
	if relKey == "mcp_config.json" {
		return "mcp", filepath.Join(opts.ConfigDir, "mcp_config.json"), "", "", opts.IncludeMCPConfig && opts.ConfigDir != ""
	}
	return "", "", "", "", false
}

func cleanupEmptySkillParents(dir, stopAt string) {
	stopClean := filepath.Clean(stopAt)
	for {
		cur := filepath.Clean(dir)
		if cur == stopClean || !strings.HasPrefix(cur, stopClean+string(filepath.Separator)) {
			break
		}
		if err := os.Remove(cur); err != nil {
			break
		}
		dir = filepath.Dir(cur)
	}
}

func classifyLocalFile(localPath, repoSum string, remoteTime time.Time, force bool, tr *i18n.Translator) (ActionKind, string) {
	if tr == nil {
		tr = i18n.Default()
	}
	st, err := os.Stat(localPath)
	if os.IsNotExist(err) {
		return ActionImport, tr.T(i18n.KeyCustReasonNewFile)
	}
	if err != nil {
		return ActionSkipLocalNewer, tr.T(i18n.KeyCustReasonReadErr, err)
	}
	localData, err := os.ReadFile(localPath)
	if err == nil && sha256Hex(localData) == repoSum {
		return ActionSkipUnchanged, tr.T(i18n.KeyCustReasonUnchanged)
	}
	if force {
		return ActionUpdate, tr.T(i18n.KeyCustReasonForced)
	}
	if !remoteTime.IsZero() && remoteTime.After(st.ModTime().UTC()) {
		return ActionUpdate, tr.T(i18n.KeyCustReasonRemoteNewer)
	}
	return ActionSkipLocalNewer, tr.T(i18n.KeyCustReasonLocalNewer)
}

func collectLocalPlugins(configDir string) ([]PluginEntry, error) {
	byName := map[string]PluginEntry{}

	// 1. Read enabled/install provenance from <configDir>/config.json -> plugins.
	cfgPath := filepath.Join(configDir, "config.json")
	if raw, err := os.ReadFile(cfgPath); err == nil {
		var doc struct {
			Plugins map[string]struct {
				Enabled       bool `json:"enabled"`
				InstalledFrom struct {
					ID          string `json:"id"`
					Marketplace string `json:"marketplace"`
					Version     string `json:"version"`
				} `json:"installedFrom"`
				InstallProvenance struct {
					InstalledAt string `json:"installedAt"`
				} `json:"installProvenance"`
			} `json:"plugins"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			for name, p := range doc.Plugins {
				byName[name] = PluginEntry{
					Name:        name,
					CatalogID:   p.InstalledFrom.ID,
					Marketplace: p.InstalledFrom.Marketplace,
					Version:     p.InstalledFrom.Version,
					Enabled:     p.Enabled,
					InstalledAt: p.InstallProvenance.InstalledAt,
				}
			}
		}
	}

	// 2. Enrich with descriptions/versions from <configDir>/plugins/*/plugin.json.
	pluginsDir := filepath.Join(configDir, "plugins")
	if entries, err := os.ReadDir(pluginsDir); err == nil {
		for _, ent := range entries {
			if !ent.IsDir() {
				continue
			}
			pjPath := filepath.Join(pluginsDir, ent.Name(), "plugin.json")
			raw, err := os.ReadFile(pjPath)
			if err != nil {
				continue
			}
			var pj struct {
				Name        string `json:"name"`
				Version     string `json:"version"`
				Description string `json:"description"`
			}
			if json.Unmarshal(raw, &pj) != nil {
				continue
			}
			key := ent.Name()
			entry := byName[key]
			if entry.Name == "" {
				entry.Name = key
				if pj.Name != "" {
					entry.Name = pj.Name
				}
			}
			if entry.Version == "" && pj.Version != "" {
				entry.Version = pj.Version
			}
			if pj.Description != "" {
				entry.Description = pj.Description
			}
			byName[key] = entry
		}
	}

	list := make([]PluginEntry, 0, len(byName))
	for _, e := range byName {
		list = append(list, e)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	return list, nil
}

func updatePluginsManifest(configDir, manifestPath, machineName string, pretend bool) (bool, error) {
	entries, err := collectLocalPlugins(configDir)
	if err != nil {
		return false, err
	}

	var manifest PluginsManifest
	origBytes, err := os.ReadFile(manifestPath)
	if err == nil {
		_ = json.Unmarshal(origBytes, &manifest)
	}
	if manifest.FormatVersion == 0 {
		manifest.FormatVersion = 1
	}
	if manifest.Machines == nil {
		manifest.Machines = map[string][]PluginEntry{}
	}

	if len(entries) == 0 && len(manifest.Machines) == 0 {
		return false, nil
	}
	if len(entries) == 0 {
		delete(manifest.Machines, machineName)
	} else {
		manifest.Machines[machineName] = entries
	}

	newBytes, err := marshalPretty(manifest)
	if err != nil {
		return false, err
	}
	if bytes.Equal(origBytes, newBytes) {
		return false, nil
	}
	if !pretend {
		if err := atomicWriteBytes(manifestPath, newBytes, 0o644); err != nil {
			return false, err
		}
	}
	return true, nil
}

func loadMetadata(path string) (MetadataStore, []byte) {
	meta := MetadataStore{Files: map[string]FileMeta{}}
	raw, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(raw, &meta)
		if meta.Files == nil {
			meta.Files = map[string]FileMeta{}
		}
	}
	return meta, raw
}

func listSkillDirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, ent := range entries {
		if ent.IsDir() && !shouldSkipSkillEntry(ent.Name(), true) {
			out = append(out, ent.Name())
		}
	}
	sort.Strings(out)
	return out
}

func shouldSkipSkillEntry(name string, isDir bool) bool {
	low := strings.ToLower(name)
	if isDir {
		return low == "node_modules" || low == ".git" || low == "__pycache__"
	}
	return low == ".ds_store" || strings.HasSuffix(low, ".pyc") || strings.HasSuffix(low, ".lock")
}

func readFileDigestAndTime(path string) ([]byte, string, time.Time, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	return data, sha256Hex(data), st.ModTime().UTC(), nil
}

func sha256Hex(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func marshalPretty(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

func atomicWriteBytes(dst string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".agysync-cust-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}
