package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadAndDefaults(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "nested", "config.yaml")

	cfg := &Config{
		MachineName: "gentoo-box",
		RemoteURL:   "git@github.com:user/data.git",
		Roots: map[string]string{
			"source": "/home/brian/Source",
			"home":   "/home/brian",
		},
	}

	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if loaded.MachineName != "gentoo-box" {
		t.Fatalf("MachineName = %q, want gentoo-box", loaded.MachineName)
	}
	if loaded.Branch != "main" {
		t.Fatalf("Branch = %q, want main", loaded.Branch)
	}
	if loaded.Language != "auto" {
		t.Fatalf("Language = %q, want auto", loaded.Language)
	}
	if loaded.Color != "auto" {
		t.Fatalf("Color = %q, want auto", loaded.Color)
	}
	if loaded.Sync.MaxFileSizeMB != 40 {
		t.Fatalf("MaxFileSizeMB = %d, want 40", loaded.Sync.MaxFileSizeMB)
	}
	if loaded.Sync.KeepPreSyncBackups != 10 {
		t.Fatalf("KeepPreSyncBackups = %d, want 10", loaded.Sync.KeepPreSyncBackups)
	}
	if loaded.Roots["source"] != "/home/brian/Source" {
		t.Fatalf("Roots[source] = %q", loaded.Roots["source"])
	}
}

func TestDefaultConfigPathEnvOverride(t *testing.T) {
	t.Setenv(EnvConfigPath, "/tmp/custom-agysync.yaml")
	got, err := DefaultConfigPath()
	if err != nil {
		t.Fatalf("DefaultConfigPath failed: %v", err)
	}
	if got != "/tmp/custom-agysync.yaml" {
		t.Fatalf("got %q, want /tmp/custom-agysync.yaml", got)
	}
}

func TestSuggestRoots(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home", "brian")
	cfgDir := filepath.Join(home, ".gemini", "config")
	projDir := filepath.Join(cfgDir, "projects")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	slashHome := filepath.ToSlash(home)
	uriPrefix := "file://" + slashHome
	if slashHome[0] != '/' {
		uriPrefix = "file:///" + slashHome
	}

	p1 := `{"id":"1","projectResources":{"resources":[{"folderUri":"` + uriPrefix + `/Source/Antigravity/proj1"}]}}`
	p2 := `{"id":"2","projectResources":{"resources":[{"folderUri":"` + uriPrefix + `/Source/Antigravity/proj2"}]}}`
	p3 := `{"id":"3","projectResources":{"resources":[{"folderUri":"` + uriPrefix + `/Linux%20Stuff/vpn"}]}}`

	if err := os.WriteFile(filepath.Join(projDir, "1.json"), []byte(p1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "2.json"), []byte(p2), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "3.json"), []byte(p3), 0o644); err != nil {
		t.Fatal(err)
	}

	roots, err := SuggestRoots(cfgDir, home)
	if err != nil {
		t.Fatalf("SuggestRoots failed: %v", err)
	}
	if roots["home"] != home {
		t.Fatalf("roots[home] = %q, want %q", roots["home"], home)
	}
	if roots["source"] != filepath.Join(home, "Source") {
		t.Fatalf("roots[source] = %q, want %q", roots["source"], filepath.Join(home, "Source"))
	}
	if roots["linux_stuff"] != filepath.Join(home, "Linux Stuff") {
		t.Fatalf("roots[linux_stuff] = %q, want %q", roots["linux_stuff"], filepath.Join(home, "Linux Stuff"))
	}
}

func TestLegacyDefaultsAndExplicitCustomizationFlags(t *testing.T) {
	tmp := t.TempDir()
	customCfgDir := filepath.Join(tmp, "sandbox-gemini", "config")

	legacyPath := filepath.Join(tmp, "legacy.yaml")
	legacyYAML := "machine_name: old-box\nconfig_dir: " + customCfgDir + "\n"
	if err := os.WriteFile(legacyPath, []byte(legacyYAML), 0o644); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(legacyPath)
	if err != nil {
		t.Fatalf("Load legacy failed: %v", err)
	}
	wantGeminiDir := filepath.Join(tmp, "sandbox-gemini")
	if loaded.GeminiDir != wantGeminiDir {
		t.Fatalf("GeminiDir = %q, want %q", loaded.GeminiDir, wantGeminiDir)
	}
	if !loaded.Sync.GlobalRulesEnabled() || !loaded.Sync.GlobalSkillsEnabled() || !loaded.Sync.PluginsManifestEnabled() {
		t.Fatalf("expected rules, skills, and plugins manifest enabled by default")
	}
	if loaded.Sync.MCPConfigEnabled() {
		t.Fatalf("expected include_mcp_config disabled by default")
	}

	explicitPath := filepath.Join(tmp, "explicit.yaml")
	explicit := &Config{
		MachineName: "custom-box",
		ConfigDir:   customCfgDir,
		Sync: SyncOptions{
			IncludeGlobalRules:     BoolPtr(false),
			IncludeGlobalSkills:    BoolPtr(false),
			IncludePluginsManifest: BoolPtr(false),
			IncludeMCPConfig:       BoolPtr(true),
		},
	}
	if err := Save(explicitPath, explicit); err != nil {
		t.Fatalf("Save explicit failed: %v", err)
	}
	reloaded, err := Load(explicitPath)
	if err != nil {
		t.Fatalf("Load explicit failed: %v", err)
	}
	if reloaded.Sync.GlobalRulesEnabled() || reloaded.Sync.GlobalSkillsEnabled() || reloaded.Sync.PluginsManifestEnabled() {
		t.Fatalf("expected explicit false flags preserved, got rules=%v skills=%v plugins=%v",
			reloaded.Sync.GlobalRulesEnabled(), reloaded.Sync.GlobalSkillsEnabled(), reloaded.Sync.PluginsManifestEnabled())
	}
	if !reloaded.Sync.MCPConfigEnabled() {
		t.Fatalf("expected explicit include_mcp_config=true preserved")
	}
}

func TestLanguageSaveLoadAndPeek(t *testing.T) {
	tmp := t.TempDir()
	esPath := filepath.Join(tmp, "es.yaml")
	enPath := filepath.Join(tmp, "en.yaml")

	if got := PeekLanguage(filepath.Join(tmp, "missing.yaml")); got != "" {
		t.Fatalf("PeekLanguage missing = %q, want empty", got)
	}

	if err := Save(esPath, &Config{MachineName: "box", Language: "es"}); err != nil {
		t.Fatalf("Save es failed: %v", err)
	}
	if err := Save(enPath, &Config{MachineName: "box", Language: "en"}); err != nil {
		t.Fatalf("Save en failed: %v", err)
	}

	if got := PeekLanguage(esPath); got != "es" {
		t.Fatalf("PeekLanguage es = %q, want es", got)
	}
	if got := PeekLanguage(enPath); got != "en" {
		t.Fatalf("PeekLanguage en = %q, want en", got)
	}

	loaded, err := Load(esPath)
	if err != nil {
		t.Fatalf("Load es failed: %v", err)
	}
	if loaded.Language != "es" {
		t.Fatalf("loaded.Language = %q, want es", loaded.Language)
	}
}

func TestColorSaveLoadAndPeek(t *testing.T) {
	tmp := t.TempDir()
	alwaysPath := filepath.Join(tmp, "always.yaml")
	neverPath := filepath.Join(tmp, "never.yaml")

	if got := PeekColor(filepath.Join(tmp, "missing.yaml")); got != "" {
		t.Fatalf("PeekColor missing = %q, want empty", got)
	}

	if err := Save(alwaysPath, &Config{MachineName: "box", Color: "always"}); err != nil {
		t.Fatalf("Save always failed: %v", err)
	}
	if err := Save(neverPath, &Config{MachineName: "box", Color: "never"}); err != nil {
		t.Fatalf("Save never failed: %v", err)
	}

	if got := PeekColor(alwaysPath); got != "always" {
		t.Fatalf("PeekColor always = %q, want always", got)
	}
	if got := PeekColor(neverPath); got != "never" {
		t.Fatalf("PeekColor never = %q, want never", got)
	}

	loaded, err := Load(alwaysPath)
	if err != nil {
		t.Fatalf("Load always failed: %v", err)
	}
	if loaded.Color != "always" {
		t.Fatalf("loaded.Color = %q, want always", loaded.Color)
	}
}

func TestKeyListGetSetUnset(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.yaml")
	customCfgDir := filepath.Join(tmp, "gemini", "config")

	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatalf("DefaultConfig failed: %v", err)
	}
	cfg.MachineName = "initial-box"
	cfg.ConfigDir = customCfgDir
	cfg.GeminiDir = filepath.Join(tmp, "gemini")
	cfg.Roots = map[string]string{
		"home": filepath.Join(tmp, "home"),
		"work": filepath.Join(tmp, "work"),
	}
	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	entries := ListEntries(cfg)
	if len(entries) != 21 { // 11 scalars + 2 roots + 8 sync
		t.Fatalf("expected 21 entries, got %d: %+v", len(entries), entries)
	}
	if entries[0].Key != "machine_name" || entries[0].Value != "initial-box" {
		t.Fatalf("unexpected first entry: %+v", entries[0])
	}
	if entries[1].Key != "tags" || entries[1].Value != "" {
		t.Fatalf("unexpected tags entry: %+v", entries[1])
	}
	if entries[11].Key != "roots.home" || entries[12].Key != "roots.work" {
		t.Fatalf("expected sorted roots entries at [11..12], got %+v %+v", entries[11], entries[12])
	}
	if entries[len(entries)-1].Key != "sync.include_mcp_config" || entries[len(entries)-1].Value != "false" {
		t.Fatalf("unexpected last entry: %+v", entries[len(entries)-1])
	}

	// Set all scalar, root, and sync.* keys.
	setCases := []struct {
		key  string
		in   string
		want string
	}{
		{"machine_name", "  renamed-box  ", "renamed-box"},
		{"tags", " Work, desktop, WORK ", "work,desktop"},
		{"language", "ES-mx", "es"},
		{"color", "Y", "always"},
		{"gemini_dir", filepath.Join(tmp, "alt-gemini"), filepath.Join(tmp, "alt-gemini")},
		{"antigravity_dir", filepath.Join(tmp, "alt-agy"), filepath.Join(tmp, "alt-agy")},
		{"config_dir", customCfgDir, customCfgDir},
		{"repo_path", filepath.Join(tmp, "repo"), filepath.Join(tmp, "repo")},
		{"remote_url", "git@github.com:user/repo.git", "git@github.com:user/repo.git"},
		{"branch", "develop", "develop"},
		{"backup_dir", filepath.Join(tmp, "backups"), filepath.Join(tmp, "backups")},
		{"roots.projects_1", `C:\Users\demo\Projects`, `C:\Users\demo\Projects`},
		{"sync.include_step_outputs", "1", "true"},
		{"sync.include_thinking_in_md", "yes", "true"},
		{"sync.max_file_size_mb", "80", "80"},
		{"sync.keep_pre_sync_backups", "15", "15"},
		{"sync.include_global_rules", "false", "false"},
		{"sync.include_global_skills", "0", "false"},
		{"sync.include_plugins_manifest", "no", "false"},
		{"sync.include_mcp_config", "TRUE", "true"},
	}
	for _, tc := range setCases {
		got, err := SetValue(cfg, tc.key, tc.in)
		if err != nil {
			t.Fatalf("SetValue(%q, %q) failed: %v", tc.key, tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("SetValue(%q, %q) = %q, want %q", tc.key, tc.in, got, tc.want)
		}
	}

	if err := Save(cfgPath, cfg); err != nil {
		t.Fatalf("Save after SetValue failed: %v", err)
	}
	reloaded, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load after SetValue failed: %v", err)
	}
	for _, tc := range setCases {
		got, err := GetValue(reloaded, tc.key)
		if err != nil {
			t.Fatalf("GetValue(%q) failed: %v", tc.key, err)
		}
		if got != tc.want {
			t.Fatalf("GetValue(%q) after reload = %q, want %q", tc.key, got, tc.want)
		}
	}

	// Unset roots.<name>
	removed, newVal, err := UnsetValue(reloaded, "roots.projects_1")
	if err != nil || !removed || newVal != "" {
		t.Fatalf("UnsetValue(roots.projects_1) = (%v, %q, %v), want (true, \"\", nil)", removed, newVal, err)
	}
	if _, err := GetValue(reloaded, "roots.projects_1"); !errors.Is(err, ErrRootNotFound) {
		t.Fatalf("expected ErrRootNotFound after unset, got %v", err)
	}

	// Unset remote_url clears it; unset gemini_dir re-derives from config_dir; unset language resets to auto; unset sync.* resets defaults.
	if removed, newVal, err := UnsetValue(reloaded, "remote_url"); err != nil || removed || newVal != "" {
		t.Fatalf("UnsetValue(remote_url) = (%v, %q, %v)", removed, newVal, err)
	}
	if removed, newVal, err := UnsetValue(reloaded, "gemini_dir"); err != nil || removed || newVal != filepath.Dir(customCfgDir) {
		t.Fatalf("UnsetValue(gemini_dir) = (%v, %q, %v), want %q", removed, newVal, err, filepath.Dir(customCfgDir))
	}
	if _, newVal, err := UnsetValue(reloaded, "language"); err != nil || newVal != "auto" {
		t.Fatalf("UnsetValue(language) = (%q, %v), want auto", newVal, err)
	}
	if removed, newVal, err := UnsetValue(reloaded, "tags"); err != nil || removed || newVal != "" {
		t.Fatalf("UnsetValue(tags) = (%v, %q, %v), want (false, \"\", nil)", removed, newVal, err)
	}
	if got := LocalIgnorePath(reloaded); got != filepath.Join(filepath.Dir(cfgPath), ".agysyncignore") {
		t.Fatalf("LocalIgnorePath = %q, want %q", got, filepath.Join(filepath.Dir(cfgPath), ".agysyncignore"))
	}
	if _, newVal, err := UnsetValue(reloaded, "color"); err != nil || newVal != "auto" {
		t.Fatalf("UnsetValue(color) = (%q, %v), want auto", newVal, err)
	}
	if _, newVal, err := UnsetValue(reloaded, "sync.max_file_size_mb"); err != nil || newVal != "40" {
		t.Fatalf("UnsetValue(sync.max_file_size_mb) = (%q, %v), want 40", newVal, err)
	}
	if _, newVal, err := UnsetValue(reloaded, "sync.include_global_rules"); err != nil || newVal != "true" {
		t.Fatalf("UnsetValue(sync.include_global_rules) = (%q, %v), want true", newVal, err)
	}
	if _, newVal, err := UnsetValue(reloaded, "sync.include_mcp_config"); err != nil || newVal != "false" {
		t.Fatalf("UnsetValue(sync.include_mcp_config) = (%q, %v), want false", newVal, err)
	}
	if _, newVal, err := UnsetValue(reloaded, "sync.include_step_outputs"); err != nil || newVal != "false" {
		t.Fatalf("UnsetValue(sync.include_step_outputs) = (%q, %v), want false", newVal, err)
	}
}

func TestKeyValidationErrors(t *testing.T) {
	cfg, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}

	errCases := []struct {
		op      string
		key     string
		val     string
		wantErr error
	}{
		{"get", "unknown_key", "", ErrUnknownKey},
		{"get", "roots", "", ErrUnknownKey},
		{"get", "sync", "", ErrUnknownKey},
		{"get", "roots.missing", "", ErrRootNotFound},
		{"get", "roots.bad/name", "", ErrInvalidRootName},
		{"set", "unknown_key", "x", ErrUnknownKey},
		{"set", "roots", "/tmp", ErrUnknownKey},
		{"set", "roots.", "/tmp", ErrInvalidRootName},
		{"set", "roots.-bad", "/tmp", ErrInvalidRootName},
		{"set", "roots.bad/name", "/tmp", ErrInvalidRootName},
		{"set", "roots.ok", "   ", ErrInvalidValue},
		{"set", "machine_name", "", ErrInvalidValue},
		{"set", "tags", "bad tag", ErrInvalidValue},
		{"set", "remote_url", "  ", ErrInvalidValue},
		{"set", "branch", "my branch", ErrInvalidValue},
		{"set", "language", "fr", ErrInvalidValue},
		{"set", "color", "purple", ErrInvalidValue},
		{"set", "sync.include_mcp_config", "maybe", ErrInvalidValue},
		{"set", "sync.max_file_size_mb", "0", ErrInvalidValue},
		{"set", "sync.keep_pre_sync_backups", "-2", ErrInvalidValue},
		{"set", "sync.max_file_size_mb", "abc", ErrInvalidValue},
		{"unset", "unknown_key", "", ErrUnknownKey},
		{"unset", "roots.missing", "", ErrRootNotFound},
		{"unset", "roots.bad/name", "", ErrInvalidRootName},
	}

	for _, tc := range errCases {
		var gotErr error
		switch tc.op {
		case "get":
			_, gotErr = GetValue(cfg, tc.key)
		case "set":
			_, gotErr = SetValue(cfg, tc.key, tc.val)
		case "unset":
			_, _, gotErr = UnsetValue(cfg, tc.key)
		}
		if !errors.Is(gotErr, tc.wantErr) {
			t.Errorf("%s(%q, %q) err = %v, want %v", tc.op, tc.key, tc.val, gotErr, tc.wantErr)
		}
	}
}

func TestSuggestRootsGitFolder(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home", "user")
	cfgDir := filepath.Join(home, ".gemini", "config")
	projDir := filepath.Join(cfgDir, "projects")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	slashHome := filepath.ToSlash(home)
	uriPrefix := "file://" + slashHome
	if slashHome[0] != '/' {
		uriPrefix = "file:///" + slashHome
	}

	p1 := `{"id":"1","projectResources":{"resources":[{"gitFolder":{"folderUri":"` + uriPrefix + `/Projects/app-one"}}]}}`
	if err := os.WriteFile(filepath.Join(projDir, "1.json"), []byte(p1), 0o644); err != nil {
		t.Fatal(err)
	}

	roots, err := SuggestRoots(cfgDir, home)
	if err != nil {
		t.Fatalf("SuggestRoots failed: %v", err)
	}
	if roots["projects"] != filepath.Join(home, "Projects") {
		t.Fatalf("roots[projects] = %q, want %q", roots["projects"], filepath.Join(home, "Projects"))
	}
}

func TestNormalizeColorModeAndJSONTags(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"auto", "auto", true},
		{" AUTO ", "auto", true},
		{"always", "always", true},
		{"y", "always", true},
		{"Y", "always", true},
		{"never", "never", true},
		{"n", "never", true},
		{"N", "never", true},
		{"invalid", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := NormalizeColorMode(tc.in)
		if ok != tc.ok || got != tc.want {
			t.Errorf("NormalizeColorMode(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	cfg := &Config{
		MachineName:    "box",
		AntigravityDir: "/a",
		ConfigDir:      "/c",
		RepoPath:       "/r",
		RemoteURL:      "git@example.com:r.git",
		Branch:         "main",
		BackupDir:      "/b",
		Roots:          map[string]string{"home": "/home/u"},
		ConfigPath:     "/cfg/config.yaml",
		Sync:           SyncOptions{MaxFileSizeMB: 40, KeepPreSyncBackups: 10},
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatalf("marshal Config: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal Config JSON: %v", err)
	}
	for _, key := range []string{"machine_name", "antigravity_dir", "config_dir", "repo_path", "remote_url", "branch", "backup_dir", "roots", "sync", "config_path"} {
		if _, exists := m[key]; !exists {
			t.Errorf("expected snake_case key %q in Config JSON: %s", key, raw)
		}
	}
	entryRaw, err := json.Marshal(Entry{Key: "machine_name", Value: "box"})
	if err != nil {
		t.Fatalf("marshal Entry: %v", err)
	}
	if string(entryRaw) != `{"key":"machine_name","value":"box"}` {
		t.Errorf("unexpected Entry JSON: %s", entryRaw)
	}
}
