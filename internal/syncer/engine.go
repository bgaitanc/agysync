package syncer

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
)

// Engine coordinates backup, path translation, Git operations, and safe SQLite merging.
type Engine struct {
	Cfg            *config.Config
	Mapper         *pathmap.Mapper
	RunningChecker safety.RunningChecker
	Out            io.Writer
	Err            io.Writer
}

// NewEngine creates an Engine with defaults derived from cfg.
func NewEngine(cfg *config.Config) *Engine {
	return &Engine{
		Cfg:            cfg,
		Mapper:         pathmap.New(cfg.Roots, ""),
		RunningChecker: safety.CheckAntigravityRunning,
		Out:            os.Stdout,
		Err:            os.Stderr,
	}
}

func (e *Engine) customizationOptions(forceOverwrite bool) customizations.Options {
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
	}
}

func (e *Engine) outf(format string, args ...any) {
	if e.Out != nil {
		fmt.Fprintf(e.Out, format, args...)
	}
}

func (e *Engine) errf(format string, args ...any) {
	if e.Err != nil {
		fmt.Fprintf(e.Err, format, args...)
	}
}

func resolveUUIDFilter(filter string, allIDs []string) ([]string, error) {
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
		return nil, fmt.Errorf("no se encontró ninguna conversación que coincida con %q", filter)
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("el prefijo %q coincide con %d conversaciones (%s); especifica más caracteres", filter, len(matches), strings.Join(matches, ", "))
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
	return "sin-proyecto"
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
