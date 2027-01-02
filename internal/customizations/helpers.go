package customizations

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/bgaitanc/agysync/internal/ignore"
)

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
