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
}

// ChangedCount returns the total number of exported/updated customization artifacts.
func (r *PushResult) ChangedCount() int {
	if r == nil {
		return 0
	}
	n := r.RulesExported + r.SkillFilesExported
	if r.MCPExported {
		n++
	}
	if r.PluginsManifestUpdated {
		n++
	}
	return n
}

// PullResult summarizes customization files imported or skipped during pull.
type PullResult struct {
	Actions       []FileAction
	ImportedCount int
	UpdatedCount  int
	SkippedCount  int
	CreatedPaths  []string
}

// StatusResult summarizes local vs repository customization state (read-only).
type StatusResult struct {
	LocalRules       []string
	RepoRules        []string
	LocalSkills      []string
	RepoSkills       []string
	PendingPushFiles int
	PendingPullFiles int
	MCPEnabled       bool
	PluginsCount     int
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
// to <RepoDir>/customizations/ without deleting skills belonging to other machines.
func Push(opts Options, dryRun bool, errOut io.Writer) (*PushResult, error) {
	res := &PushResult{}
	custDir := filepath.Join(opts.RepoDir, customizationsDirName)

	metaPath := filepath.Join(custDir, metadataFileName)
	meta, origMetaBytes := loadMetadata(metaPath)

	if opts.IncludeRules && opts.GeminiDir != "" {
		for _, name := range globalRuleFiles {
			src := filepath.Join(opts.GeminiDir, name)
			if !fileExists(src) {
				continue
			}
			relKey := "rules/" + name
			dst := filepath.Join(custDir, "rules", name)
			changed, oversized, err := syncFileToRepo(src, dst, relKey, opts, &meta, dryRun, errOut)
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
		if fileExists(skillsJSON) {
			changed, oversized, err := syncFileToRepo(
				skillsJSON,
				filepath.Join(custDir, "skills", "skills.json"),
				"skills/skills.json",
				opts, &meta, dryRun, errOut,
			)
			if err != nil {
				return nil, err
			}
			if oversized {
				res.SkippedOversized++
			} else if changed {
				res.SkillFilesExported++
			}
		}

		localSkillsDir := filepath.Join(opts.ConfigDir, "skills")
		if entries, err := os.ReadDir(localSkillsDir); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() || ent.Type()&os.ModeSymlink != 0 || shouldSkipSkillEntry(ent.Name(), true) {
					continue
				}
				skillName := ent.Name()
				srcSkill := filepath.Join(localSkillsDir, skillName)
				dstSkill := filepath.Join(custDir, "skills", skillName)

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
					keep[relSlash] = struct{}{}

					changed, oversized, err := syncFileToRepo(p, filepath.Join(dstSkill, rel), relKey, opts, &meta, dryRun, errOut)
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

				if !dryRun && dirExists(dstSkill) {
					pruneStaleSkillFiles(dstSkill, skillName, keep, &meta)
				}
			}
		}
	}

	if opts.IncludeMCPConfig && opts.ConfigDir != "" {
		mcpSrc := filepath.Join(opts.ConfigDir, "mcp_config.json")
		if fileExists(mcpSrc) {
			changed, oversized, err := syncFileToRepo(
				mcpSrc,
				filepath.Join(custDir, "mcp_config.json"),
				"mcp_config.json",
				opts, &meta, dryRun, errOut,
			)
			if err != nil {
				return nil, err
			}
			if oversized {
				res.SkippedOversized++
			} else if changed {
				res.MCPExported = true
			}
		}
	}

	if opts.IncludePluginsManifest && opts.ConfigDir != "" {
		updated, err := updatePluginsManifest(opts.ConfigDir, filepath.Join(custDir, pluginsFileName), opts.MachineName, dryRun)
		if err != nil {
			return nil, err
		}
		res.PluginsManifestUpdated = updated
	}

	if !dryRun {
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
// into local directories, preserving newer local files unless ForceOverwrite is true.
func Pull(opts Options, dryRun bool) (*PullResult, error) {
	res := &PullResult{}
	custDir := filepath.Join(opts.RepoDir, customizationsDirName)
	if !dirExists(custDir) {
		return res, nil
	}

	meta, _ := loadMetadata(filepath.Join(custDir, metadataFileName))
	candidates := collectPullCandidates(custDir, opts)
	trackedNewDirs := map[string]bool{}

	for _, cand := range candidates {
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

		if dryRun {
			continue
		}

		// Record created path for restore-backup before writing.
		if action == ActionImport {
			if cand.skillRootDir != "" {
				if existed, tracked := trackedNewDirs[cand.skillRootDir]; !tracked {
					dirExisted := dirExists(cand.skillRootDir)
					trackedNewDirs[cand.skillRootDir] = dirExisted
					if !dirExisted {
						res.CreatedPaths = append(res.CreatedPaths, cand.skillRootDir)
					}
				} else {
					_ = existed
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

	if pushRep, err := Push(opts, true, nil); err == nil {
		st.PendingPushFiles = pushRep.ChangedCount()
	}
	if pullRep, err := Pull(opts, true); err == nil {
		st.PendingPullFiles = pullRep.ImportedCount + pullRep.UpdatedCount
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

func syncFileToRepo(src, dst, relKey string, opts Options, meta *MetadataStore, dryRun bool, errOut io.Writer) (changed bool, oversized bool, err error) {
	info, err := os.Stat(src)
	if err != nil {
		return false, false, err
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

	if !dryRun {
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

func pruneStaleSkillFiles(dstSkill, skillName string, keep map[string]struct{}, meta *MetadataStore) {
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
			if os.Remove(p) == nil {
				delete(meta.Files, "skills/"+skillName+"/"+relSlash)
			}
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i])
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

func updatePluginsManifest(configDir, manifestPath, machineName string, dryRun bool) (bool, error) {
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
	if !dryRun {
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
