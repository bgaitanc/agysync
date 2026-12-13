package customizations

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bgaitanc/agysync/internal/tombstones"
)

func TestPushPullMultiMachineSkillsRulesPluginsAndMCP(t *testing.T) {
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "repo")

	gentooGem := filepath.Join(tmp, "gentoo", ".gemini")
	gentooCfg := filepath.Join(gentooGem, "config")
	winGem := filepath.Join(tmp, "windows", ".gemini")
	winCfg := filepath.Join(winGem, "config")

	mustWrite := func(p, content string, mtime time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if !mtime.IsZero() {
			if err := os.Chtimes(p, mtime, mtime); err != nil {
				t.Fatal(err)
			}
		}
	}

	tOld := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	tNew := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

	// Seed Gentoo: older GEMINI.md, gentoo-skill, flutter plugin, mcp_config.json
	mustWrite(filepath.Join(gentooGem, "GEMINI.md"), "# Old Gentoo Rule\n", tOld)
	mustWrite(filepath.Join(gentooCfg, "skills", "gentoo-skill", "SKILL.md"), "---\nname: gentoo-skill\n---\n", tOld)
	mustWrite(filepath.Join(gentooCfg, "skills", "gentoo-skill", "node_modules", "ignored.js"), "skip", tOld)
	mustWrite(filepath.Join(gentooCfg, "config.json"), `{"plugins":{"flutter":{"enabled":true,"installedFrom":{"id":"off/flutter","marketplace":"off","version":"1.0.7"}}}}`, tOld)
	mustWrite(filepath.Join(gentooCfg, "plugins", "flutter", "plugin.json"), `{"name":"flutter","version":"1.0.7","description":"Flutter tools"}`, tOld)
	mustWrite(filepath.Join(gentooCfg, "mcp_config.json"), `{"mcpServers":{"gopls":{"command":"/usr/bin/gopls"}}}`, tOld)

	// Seed Windows: NEWER GEMINI.md, win-skill, superpowers plugin, mcp_config.json
	mustWrite(filepath.Join(winGem, "GEMINI.md"), "# Newer Windows Rule\n", tNew)
	mustWrite(filepath.Join(winCfg, "skills", "win-skill", "SKILL.md"), "---\nname: win-skill\n---\n", tNew)
	mustWrite(filepath.Join(winCfg, "config.json"), `{"plugins":{"superpowers":{"enabled":false,"installedFrom":{"id":"partner/superpowers","marketplace":"partner","version":"7.0.2"}}}}`, tNew)
	mustWrite(filepath.Join(winCfg, "mcp_config.json"), `{"mcpServers":{"gopls":{"command":"C:\\Go\\bin\\gopls.exe"}}}`, tNew)

	gentooOpts := Options{
		MachineName:            "gentoo-main",
		GeminiDir:              gentooGem,
		ConfigDir:              gentooCfg,
		RepoDir:                repoDir,
		IncludeRules:           true,
		IncludeSkills:          true,
		IncludePluginsManifest: true,
		IncludeMCPConfig:       false,
		MaxFileSizeBytes:       1024 * 1024,
	}
	winOpts := Options{
		MachineName:            "windows-pc",
		GeminiDir:              winGem,
		ConfigDir:              winCfg,
		RepoDir:                repoDir,
		IncludeRules:           true,
		IncludeSkills:          true,
		IncludePluginsManifest: true,
		IncludeMCPConfig:       false,
		MaxFileSizeBytes:       1024 * 1024,
	}

	// 1. Gentoo pushes first
	p1, err := Push(gentooOpts, false, nil)
	if err != nil {
		t.Fatalf("Gentoo Push failed: %v", err)
	}
	if p1.RulesExported != 1 || p1.SkillFilesExported != 1 || !p1.PluginsManifestUpdated || p1.MCPExported {
		t.Fatalf("unexpected Gentoo Push result: %+v", p1)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "customizations", "skills", "gentoo-skill", "node_modules")); !os.IsNotExist(err) {
		t.Fatalf("node_modules should be excluded")
	}
	if _, err := os.Stat(filepath.Join(repoDir, "customizations", "mcp_config.json")); !os.IsNotExist(err) {
		t.Fatalf("mcp_config.json should NOT be exported when IncludeMCPConfig=false")
	}

	// Idempotent second push from Gentoo -> 0 changes
	p1Again, err := Push(gentooOpts, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p1Again.ChangedCount() != 0 {
		t.Fatalf("expected 0 changes on second Gentoo push, got %+v", p1Again)
	}

	// 2. Windows pushes BEFORE pulling -> must NOT delete gentoo-skill!
	p2, err := Push(winOpts, false, nil)
	if err != nil {
		t.Fatalf("Windows Push failed: %v", err)
	}
	if p2.RulesExported != 1 || p2.SkillFilesExported != 1 || !p2.PluginsManifestUpdated {
		t.Fatalf("unexpected Windows Push result: %+v", p2)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "customizations", "skills", "gentoo-skill", "SKILL.md")); err != nil {
		t.Fatalf("Windows push deleted gentoo-skill from repo! %v", err)
	}

	// 3. Windows pulls -> imports gentoo-skill, skips GEMINI.md (unchanged)
	wPull, err := Pull(winOpts, false)
	if err != nil {
		t.Fatalf("Windows Pull failed: %v", err)
	}
	if wPull.ImportedCount != 1 {
		t.Fatalf("Windows Pull ImportedCount = %d, want 1 (gentoo-skill)", wPull.ImportedCount)
	}
	if len(wPull.CreatedPaths) == 0 {
		t.Fatalf("expected CreatedPaths recorded for new skill dir")
	}

	// 4. Gentoo pulls -> receives Newer Windows Rule (tNew > tOld) AND win-skill
	gPull, err := Pull(gentooOpts, false)
	if err != nil {
		t.Fatalf("Gentoo Pull failed: %v", err)
	}
	if gPull.ImportedCount != 1 || gPull.UpdatedCount != 1 {
		t.Fatalf("Gentoo Pull = %+v, want Imported=1 Updated=1", gPull)
	}

	gotGentooRule, _ := os.ReadFile(filepath.Join(gentooGem, "GEMINI.md"))
	if string(gotGentooRule) != "# Newer Windows Rule\n" {
		t.Fatalf("Gentoo GEMINI.md not updated to newer Windows rule: %q", string(gotGentooRule))
	}

	// Both machines must keep their own local mcp_config.json untouched.
	gotGentooMCP, _ := os.ReadFile(filepath.Join(gentooCfg, "mcp_config.json"))
	if string(gotGentooMCP) != `{"mcpServers":{"gopls":{"command":"/usr/bin/gopls"}}}` {
		t.Fatalf("Gentoo mcp_config.json unexpectedly modified: %q", string(gotGentooMCP))
	}

	// Verify plugins-installed.json has both machines cleanly.
	manBytes, err := os.ReadFile(filepath.Join(repoDir, "customizations", pluginsFileName))
	if err != nil {
		t.Fatal(err)
	}
	var man PluginsManifest
	if err := json.Unmarshal(manBytes, &man); err != nil {
		t.Fatal(err)
	}
	if len(man.Machines["gentoo-main"]) != 1 || man.Machines["gentoo-main"][0].Description != "Flutter tools" {
		t.Fatalf("gentoo plugins manifest unexpected: %+v", man.Machines["gentoo-main"])
	}
	if len(man.Machines["windows-pc"]) != 1 || man.Machines["windows-pc"][0].Name != "superpowers" {
		t.Fatalf("windows plugins manifest unexpected: %+v", man.Machines["windows-pc"])
	}

	// Verify local newer GEMINI.md protection when Windows edits locally after pull.
	tNewer := tNew.Add(time.Hour)
	mustWrite(filepath.Join(winGem, "GEMINI.md"), "# Even Newer Local Windows Edit\n", tNewer)
	wPretend, err := Pull(winOpts, true)
	if err != nil {
		t.Fatal(err)
	}
	foundSkip := false
	for _, a := range wPretend.Actions {
		if a.RelPath == "rules/GEMINI.md" && a.Action == ActionSkipLocalNewer {
			foundSkip = true
		}
	}
	if !foundSkip {
		t.Fatalf("expected rules/GEMINI.md to be skip_local_newer, got %+v", wPretend.Actions)
	}
}

func TestOptInMCPConfigSync(t *testing.T) {
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "repo")
	srcCfg := filepath.Join(tmp, "src", ".gemini", "config")
	dstCfg := filepath.Join(tmp, "dst", ".gemini", "config")

	if err := os.MkdirAll(srcCfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcCfg, "mcp_config.json"), []byte(`{"mcpServers":{"demo":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	pushRes, err := Push(Options{
		MachineName:      "src",
		ConfigDir:        srcCfg,
		RepoDir:          repoDir,
		IncludeMCPConfig: true,
	}, false, nil)
	if err != nil || !pushRes.MCPExported {
		t.Fatalf("opt-in MCP push failed: res=%+v err=%v", pushRes, err)
	}

	// Pulling with IncludeMCPConfig=false must ignore mcp_config.json in repo.
	pullOff, err := Pull(Options{
		ConfigDir:        dstCfg,
		RepoDir:          repoDir,
		IncludeMCPConfig: false,
	}, false)
	if err != nil || pullOff.ImportedCount != 0 {
		t.Fatalf("expected MCP ignored when disabled, got %+v err=%v", pullOff, err)
	}

	// Pulling with IncludeMCPConfig=true imports it.
	pullOn, err := Pull(Options{
		ConfigDir:        dstCfg,
		RepoDir:          repoDir,
		IncludeMCPConfig: true,
	}, false)
	if err != nil || pullOn.ImportedCount != 1 {
		t.Fatalf("expected MCP imported when enabled, got %+v err=%v", pullOn, err)
	}
}

func TestCustomizationsPruneAndZombieProtection(t *testing.T) {
	tmp := t.TempDir()
	repoDir := filepath.Join(tmp, "repo")
	aGem := filepath.Join(tmp, "a", ".gemini")
	aCfg := filepath.Join(aGem, "config")
	bGem := filepath.Join(tmp, "b", ".gemini")
	bCfg := filepath.Join(bGem, "config")

	tOld := time.Now().UTC().Add(-10 * time.Minute)
	mustWrite := func(p, content string, mtime time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if !mtime.IsZero() {
			if err := os.Chtimes(p, mtime, mtime); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Initial state on A: GEMINI.md, skills.json, skill-drop, skill-keep (with SKILL.md + extra.txt), mcp_config.json
	mustWrite(filepath.Join(aGem, "GEMINI.md"), "# Rule\n", tOld)
	mustWrite(filepath.Join(aCfg, "skills.json"), `{"enabled":["skill-keep"]}`, tOld)
	mustWrite(filepath.Join(aCfg, "skills", "skill-drop", "SKILL.md"), "drop", tOld)
	mustWrite(filepath.Join(aCfg, "skills", "skill-keep", "SKILL.md"), "keep", tOld)
	mustWrite(filepath.Join(aCfg, "skills", "skill-keep", "scripts", "extra.txt"), "extra", tOld)
	mustWrite(filepath.Join(aCfg, "mcp_config.json"), `{"mcpServers":{}}`, tOld)

	tombs := tombstones.New()
	aOpts := Options{
		MachineName:      "machine-a",
		GeminiDir:        aGem,
		ConfigDir:        aCfg,
		RepoDir:          repoDir,
		IncludeRules:     true,
		IncludeSkills:    true,
		IncludeMCPConfig: true,
		Tombstones:       tombs,
	}
	bOpts := Options{
		MachineName:      "machine-b",
		GeminiDir:        bGem,
		ConfigDir:        bCfg,
		RepoDir:          repoDir,
		IncludeRules:     true,
		IncludeSkills:    true,
		IncludeMCPConfig: true,
		Tombstones:       tombs,
	}

	if _, err := Push(aOpts, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := Pull(bOpts, false); err != nil {
		t.Fatal(err)
	}

	// Machine B also creates an unpushed local skill that was NEVER pushed to repo.
	mustWrite(filepath.Join(bCfg, "skills", "b-unpushed", "SKILL.md"), "local only", tOld)

	// Machine A deletes: GEMINI.md, skills.json, skill-drop, skill-keep/scripts/extra.txt, mcp_config.json
	_ = os.Remove(filepath.Join(aGem, "GEMINI.md"))
	_ = os.Remove(filepath.Join(aCfg, "skills.json"))
	_ = os.RemoveAll(filepath.Join(aCfg, "skills", "skill-drop"))
	_ = os.Remove(filepath.Join(aCfg, "skills", "skill-keep", "scripts", "extra.txt"))
	_ = os.Remove(filepath.Join(aCfg, "mcp_config.json"))

	// Pretend push --prune on A should not mutate repo or tombstones.
	aPrunePretend := aOpts
	aPrunePretend.Prune = true
	aPrunePretend.Tombstones = tombs.Clone()
	pretendRes, err := Push(aPrunePretend, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pretendRes.PrunedSkills) != 1 || len(pretendRes.PrunedFiles) != 4 {
		t.Fatalf("unexpected pretend prune result: %+v", pretendRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "customizations", "skills", "skill-drop", "SKILL.md")); err != nil {
		t.Fatalf("pretend push --prune should not delete repo skill")
	}

	// Real push --prune on A.
	aPrune := aOpts
	aPrune.Prune = true
	pRes, err := Push(aPrune, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pRes.PrunedSkills) != 1 || pRes.PrunedSkills[0] != "skill-drop" || len(pRes.PrunedFiles) != 4 {
		t.Fatalf("unexpected push --prune result: %+v", pRes)
	}
	if _, ok := tombs.Skills["skill-drop"]; !ok {
		t.Fatalf("expected tombstone for skill-drop")
	}
	for _, rk := range []string{"rules/GEMINI.md", "skills/skills.json", "skills/skill-keep/scripts/extra.txt", "mcp_config.json"} {
		if _, ok := tombs.Customizations[rk]; !ok {
			t.Fatalf("expected tombstone for %s", rk)
		}
	}

	// Zombie protection: Machine B pushes WITHOUT --prune -> must NOT resurrect deleted skill or files!
	bPushRes, err := Push(bOpts, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "customizations", "skills", "skill-drop")); !os.IsNotExist(err) {
		t.Fatalf("zombie skill-drop resurrected by B push")
	}
	if _, err := os.Stat(filepath.Join(repoDir, "customizations", "rules", "GEMINI.md")); !os.IsNotExist(err) {
		t.Fatalf("zombie GEMINI.md resurrected by B push")
	}
	if bPushRes.SkillFilesExported != 1 { // Only b-unpushed!
		t.Fatalf("expected only b-unpushed exported, got %+v", bPushRes)
	}

	// Pull WITHOUT --prune on B leaves all B's items untouched.
	if pullNoPrune, err := Pull(bOpts, false); err != nil || pullNoPrune.PrunedCount != 0 {
		t.Fatalf("additive pull should prune nothing: res=%+v err=%v", pullNoPrune, err)
	}
	if _, err := os.Stat(filepath.Join(bCfg, "skills", "skill-drop", "SKILL.md")); err != nil {
		t.Fatalf("skill-drop should still exist after non-prune pull")
	}

	// Modify skill-keep/scripts/extra.txt locally on B to be NEWER than tombstone -> should be protected on pull --prune.
	tFuture := time.Now().UTC().Add(5 * time.Minute)
	mustWrite(filepath.Join(bCfg, "skills", "skill-keep", "scripts", "extra.txt"), "edited locally newer", tFuture)

	bPrune := bOpts
	bPrune.Prune = true
	pullPrune, err := Pull(bPrune, false)
	if err != nil {
		t.Fatal(err)
	}
	if pullPrune.PrunedCount != 4 || pullPrune.SkippedCount != 3 {
		t.Fatalf("unexpected pullPrune counts: %+v", pullPrune)
	}
	if _, err := os.Stat(filepath.Join(bCfg, "skills", "skill-drop")); !os.IsNotExist(err) {
		t.Fatalf("expected skill-drop removed on B")
	}
	if _, err := os.Stat(filepath.Join(bGem, "GEMINI.md")); !os.IsNotExist(err) {
		t.Fatalf("expected GEMINI.md removed on B")
	}
	if _, err := os.Stat(filepath.Join(bCfg, "skills.json")); !os.IsNotExist(err) {
		t.Fatalf("expected skills.json removed on B")
	}
	if _, err := os.Stat(filepath.Join(bCfg, "mcp_config.json")); !os.IsNotExist(err) {
		t.Fatalf("expected mcp_config.json removed on B")
	}
	if _, err := os.Stat(filepath.Join(bCfg, "skills", "skill-keep", "scripts", "extra.txt")); err != nil {
		t.Fatalf("newer local extra.txt should have been protected: %v", err)
	}
	if _, err := os.Stat(filepath.Join(bCfg, "skills", "b-unpushed", "SKILL.md")); err != nil {
		t.Fatalf("unpushed b-unpushed skill MUST survive pull --prune: %v", err)
	}

	// ForceOverwrite on pull --prune removes even the newer local extra.txt and cleans empty scripts/ dir.
	bPruneForce := bPrune
	bPruneForce.ForceOverwrite = true
	pullForce, err := Pull(bPruneForce, false)
	if err != nil {
		t.Fatal(err)
	}
	if pullForce.PrunedCount != 1 {
		t.Fatalf("expected forced prune of extra.txt, got %+v", pullForce)
	}
	if _, err := os.Stat(filepath.Join(bCfg, "skills", "skill-keep", "scripts")); !os.IsNotExist(err) {
		t.Fatalf("expected empty scripts/ subdir to be removed")
	}
	if _, err := os.Stat(filepath.Join(bCfg, "skills", "skill-keep", "SKILL.md")); err != nil {
		t.Fatalf("skill-keep/SKILL.md must remain: %v", err)
	}
}
