package syncer

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/gitrepo"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/tombstones"
)

// ProgressEvent describes the current phase and optional item progress of a sync operation.
type ProgressEvent struct {
	Phase   string `json:"phase,omitempty"`
	Message string `json:"message"`
	Current int    `json:"current,omitempty"`
	Total   int    `json:"total,omitempty"`
}

// WarningEvent describes a structured non-fatal warning emitted during a sync operation.
type WarningEvent struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path,omitempty"`
}

// Engine coordinates backup, path translation, Git operations, and safe SQLite merging.
type Engine struct {
	Cfg             *config.Config
	Mapper          *pathmap.Mapper
	Git             gitrepo.Client
	RunningChecker  safety.RunningChecker
	Translator      *i18n.Translator
	Out             io.Writer
	Err             io.Writer
	OnProgress      func(ProgressEvent)
	OnWarning       func(WarningEvent)
	EnvOverride     *ignore.Env
	LocalIgnorePath string
}

// NewEngine creates an Engine with defaults derived from cfg.
func NewEngine(cfg *config.Config) *Engine {
	lang := ""
	if cfg != nil {
		lang = cfg.Language
	}
	loc, err := i18n.Resolve("", os.Getenv(config.EnvLanguage), lang)
	if err != nil {
		loc = i18n.LocaleEn
	}
	return &Engine{
		Cfg:             cfg,
		Mapper:          pathmap.New(cfg.Roots, ""),
		Git:             gitrepo.NewCLIClient(false),
		RunningChecker:  safety.CheckAntigravityRunning,
		Translator:      i18n.New(loc),
		Out:             os.Stdout,
		Err:             os.Stderr,
		LocalIgnorePath: config.LocalIgnorePath(cfg),
	}
}

func (e *Engine) gitClient() gitrepo.Client {
	if e != nil && e.Git != nil {
		return e.Git
	}
	return gitrepo.NewCLIClient(false)
}

func (e *Engine) emitWarning(code, message, p string) {
	if e == nil {
		return
	}
	if e.OnWarning != nil {
		e.OnWarning(WarningEvent{
			Code:    code,
			Message: message,
			Path:    p,
		})
	}
	if e.Err != nil {
		fmt.Fprintln(e.Err, message)
	}
}

// EffectiveEnv returns the environment used when evaluating .agysyncignore rules.
func (e *Engine) EffectiveEnv() ignore.Env {
	if e != nil && e.EnvOverride != nil {
		return *e.EnvOverride
	}
	if e == nil || e.Cfg == nil {
		return ignore.NewEnv(runtime.GOOS, "", nil)
	}
	return ignore.NewEnv(runtime.GOOS, e.Cfg.MachineName, e.Cfg.Tags)
}

// RepoIgnorePath returns the shared .agysyncignore path inside the data repository.
func (e *Engine) RepoIgnorePath() string {
	if e == nil || e.Cfg == nil {
		return ""
	}
	return filepath.Join(e.Cfg.RepoPath, ignore.FileName)
}

// LoadIgnoreMatcher loads shared and local .agysyncignore files (or returns an empty matcher when noIgnore is true).
func (e *Engine) LoadIgnoreMatcher(noIgnore bool) (*ignore.Matcher, error) {
	env := e.EffectiveEnv()
	if noIgnore {
		return ignore.Empty(env), nil
	}
	return ignore.LoadFiles(e.RepoIgnorePath(), e.LocalIgnorePath, env)
}

func (e *Engine) expandURIs(uris []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(u string) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	for _, u := range uris {
		add(u)
		if e.Mapper != nil {
			if port, changed := e.Mapper.ToPortable(u); changed {
				add(port)
			}
			if loc, changed := e.Mapper.ToLocal(u); changed {
				add(loc)
			}
		}
	}
	return out
}

func (e *Engine) buildProjectIndex() *ignore.ProjectIndex {
	var targets []ignore.ProjectTarget
	localProjs, _ := projects.ListLocalProjects(filepath.Join(e.Cfg.ConfigDir, "projects"), e.Mapper)
	for _, p := range localProjs {
		targets = append(targets, ignore.ProjectTarget{
			ID:           p.ID,
			Name:         p.Name,
			URIs:         e.expandURIs(p.FolderURIs),
			CanonicalKey: p.CanonicalKey,
		})
	}
	repoProjs, _ := projects.ListRepoProjects(filepath.Join(e.Cfg.RepoPath, "projects"), e.Mapper)
	for _, p := range repoProjs {
		targets = append(targets, ignore.ProjectTarget{
			ID:           p.ID,
			Name:         p.Name,
			URIs:         e.expandURIs(p.FolderURIs),
			CanonicalKey: p.CanonicalKey,
		})
	}
	return ignore.NewProjectIndex(targets)
}

func (e *Engine) convTargetFromSummary(cid string, sum *store.SummaryRecord) ignore.ConvTarget {
	title := ""
	projID := ""
	var uris []string
	if sum != nil {
		title = sum.Title
		projID = sum.ProjectID
		uris = e.expandURIs(sum.WorkspaceURIs)
	}
	return ignore.ConvTarget{
		ID:        cid,
		Title:     title,
		ProjectID: projID,
		URIs:      uris,
	}
}

func (e *Engine) tr() *i18n.Translator {
	if e != nil && e.Translator != nil {
		return e.Translator
	}
	return i18n.Default()
}

func (e *Engine) customizationOptions(forceOverwrite, prune, pruneIgnored, forcePush bool, matcher *ignore.Matcher, tombs *tombstones.Store) customizations.Options {
	geminiDir := strings.TrimSpace(e.Cfg.GeminiDir)
	if geminiDir == "" && strings.TrimSpace(e.Cfg.ConfigDir) != "" {
		parent := filepath.Dir(filepath.Clean(e.Cfg.ConfigDir))
		if parent != "." && parent != filepath.Clean(e.Cfg.ConfigDir) {
			geminiDir = parent
		}
	}
	return customizations.Options{
		MachineName:            e.Cfg.MachineName,
		GeminiDir:              geminiDir,
		ConfigDir:              e.Cfg.ConfigDir,
		RepoDir:                e.Cfg.RepoPath,
		IncludeRules:           e.Cfg.Sync.GlobalRulesEnabled(),
		IncludeSkills:          e.Cfg.Sync.GlobalSkillsEnabled(),
		IncludePluginsManifest: e.Cfg.Sync.PluginsManifestEnabled(),
		IncludeMCPConfig:       e.Cfg.Sync.MCPConfigEnabled(),
		MaxFileSizeBytes:       int64(e.Cfg.Sync.MaxFileSizeMB) * 1024 * 1024,
		ForceOverwrite:         forceOverwrite,
		ForcePush:              forcePush,
		Prune:                  prune,
		PruneIgnored:           pruneIgnored,
		Ignore:                 matcher,
		Tombstones:             tombs,
		Translator:             e.tr(),
		OnWarning:              e.customizationWarningHook(),
	}
}

func (e *Engine) customizationWarningHook() func(code, message, path string) {
	if e == nil || e.OnWarning == nil {
		return nil
	}
	return func(code, message, p string) {
		e.emitWarning(code, message, p)
	}
}

func (e *Engine) reportProgress(key i18n.Key, args ...any) {
	e.reportProgressStep(0, 0, key, args...)
}

func (e *Engine) reportProgressStep(current, total int, key i18n.Key, args ...any) {
	if e == nil || e.OnProgress == nil {
		return
	}
	e.OnProgress(ProgressEvent{
		Phase:   string(key),
		Message: e.tr().T(key, args...),
		Current: current,
		Total:   total,
	})
}

func hasUUIDFilter(onlyUUID string, onlyUUIDs []string) bool {
	if strings.TrimSpace(onlyUUID) != "" {
		return true
	}
	for _, u := range onlyUUIDs {
		if strings.TrimSpace(u) != "" {
			return true
		}
	}
	return false
}

func resolveUUIDFilters(onlyUUID string, onlyUUIDs []string, allIDs []string, tr *i18n.Translator) ([]string, error) {
	if tr == nil {
		tr = i18n.Default()
	}
	var raw []string
	if strings.TrimSpace(onlyUUID) != "" {
		raw = append(raw, onlyUUID)
	}
	for _, u := range onlyUUIDs {
		if strings.TrimSpace(u) != "" {
			raw = append(raw, u)
		}
	}
	if len(raw) == 0 {
		return allIDs, nil
	}
	var out []string
	seen := map[string]struct{}{}
	for _, f := range raw {
		matched, err := resolveUUIDFilter(f, allIDs, tr)
		if err != nil {
			return nil, err
		}
		for _, id := range matched {
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, id)
		}
	}
	return out, nil
}

// ListLocalConversations returns a deterministic list of local conversations with resolved
// titles (including annotation overrides) and project names. Strictly read-only.
func (e *Engine) ListLocalConversations() ([]ConvBrief, error) {
	return e.ListLocalConversationsContext(context.Background())
}

// ListLocalConversationsContext is the context-aware variant of ListLocalConversations.
func (e *Engine) ListLocalConversationsContext(ctx context.Context) ([]ConvBrief, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	e.reportProgress(i18n.KeyProgressScanLocal)
	localSummaries, allIDs, err := e.scanLocalConversations()
	if err != nil {
		return nil, err
	}
	projNames := projects.LocalProjectNames(filepath.Join(e.Cfg.ConfigDir, "projects"))

	out := make([]ConvBrief, 0, len(allIDs))
	for _, cid := range allIDs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		sum := localSummaries[cid]
		title := ""
		lastMod := ""
		var steps int64
		projID := ""
		if sum != nil {
			title = sum.Title
			lastMod = sum.LastModifiedTime
			steps = sum.StepCount
			projID = sum.ProjectID
		}
		if annTitle := extractAnnotationTitle(filepath.Join(e.Cfg.AntigravityDir, "annotations", cid+".pbtxt")); annTitle != "" {
			title = annTitle
		}
		out = append(out, ConvBrief{
			ID:               cid,
			Title:            title,
			LastModifiedTime: lastMod,
			StepCount:        steps,
			ProjectID:        projID,
			ProjectName:      resolveProjectDisplayName(sum, projNames),
		})
	}

	sort.Slice(out, func(i, j int) bool {
		ti, ei := store.ParseTimestamp(out[i].LastModifiedTime)
		tj, ej := store.ParseTimestamp(out[j].LastModifiedTime)
		switch {
		case ei == nil && ej == nil && !ti.Equal(tj):
			return ti.After(tj)
		case ei == nil && ej != nil:
			return true
		case ei != nil && ej == nil:
			return false
		case out[i].LastModifiedTime != out[j].LastModifiedTime:
			return out[i].LastModifiedTime > out[j].LastModifiedTime
		default:
			return out[i].ID < out[j].ID
		}
	})
	return out, nil
}

func resolveUUIDFilter(filter string, allIDs []string, tr *i18n.Translator) ([]string, error) {
	if tr == nil {
		tr = i18n.Default()
	}
	filter = strings.TrimSpace(strings.ToLower(filter))
	if filter == "" {
		return allIDs, nil
	}
	var matches []string
	for _, id := range allIDs {
		low := strings.ToLower(id)
		if low == filter {
			return []string{id}, nil
		}
		if strings.HasPrefix(low, filter) {
			matches = append(matches, id)
		}
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("%s", tr.T(i18n.KeySyncUUIDNotFound, filter))
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("%s", tr.T(i18n.KeySyncUUIDAmbiguous, filter, len(matches), strings.Join(matches, ", ")))
	}
	return matches, nil
}

var annotationTitleRe = regexp.MustCompile(`title:"((?:[^"\\]|\\.)*)"`)

func extractAnnotationTitle(pbtxtPath string) string {
	data, err := os.ReadFile(pbtxtPath)
	if err != nil {
		return ""
	}
	m := annotationTitleRe.FindSubmatch(data)
	if len(m) < 2 {
		return ""
	}
	raw := string(m[1])
	raw = strings.ReplaceAll(raw, `\"`, `"`)
	raw = strings.ReplaceAll(raw, `\\`, `\`)
	return raw
}

func resolveProjectDisplayName(sum *store.SummaryRecord, projNames map[string]string) string {
	if sum != nil && sum.ProjectID != "" {
		if name := strings.TrimSpace(projNames[sum.ProjectID]); name != "" {
			return name
		}
	}
	if sum != nil {
		for _, uri := range sum.WorkspaceURIs {
			if p, _, ok := pathmap.ParseFileURI(uri); ok && p != "" && p != "/" {
				base := path.Base(p)
				if base != "" && base != "." && base != "/" {
					return base
				}
			}
		}
	}
	return "no-project"
}

func copyFileIfChanged(src, dst string) (created bool, changed bool, err error) {
	srcData, err := os.ReadFile(src)
	if err != nil {
		return false, false, err
	}
	if dstData, err := os.ReadFile(dst); err == nil {
		if sha256.Sum256(srcData) == sha256.Sum256(dstData) {
			return false, false, nil
		}
		created = false
	} else if os.IsNotExist(err) {
		created = true
	} else {
		return false, false, err
	}

	if err := atomicWriteBytes(dst, srcData, 0o644); err != nil {
		return false, false, err
	}
	return created, true, nil
}

func atomicWriteBytes(dst string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".agysync-tmp-*")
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
