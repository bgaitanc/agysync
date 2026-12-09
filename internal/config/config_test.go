package config

import (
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
