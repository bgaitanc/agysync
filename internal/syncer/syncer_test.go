package syncer

import (
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/protofix"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"google.golang.org/protobuf/encoding/protowire"
	_ "modernc.org/sqlite"
)

type machineEnv struct {
	engine   *Engine
	agyDir   string
	cfgDir   string
	repoDir  string
	backDir  string
	projDir  string
}

func setupSimulatedMachine(t *testing.T, rootDir, name, osTarget, bareRemote string, roots map[string]string) *machineEnv {
	t.Helper()
	agyDir := filepath.Join(rootDir, "antigravity")
	cfgDir := filepath.Join(rootDir, "config")
	repoDir := filepath.Join(rootDir, "repo-data")
	backDir := filepath.Join(rootDir, "backups")
	projDir := filepath.Join(cfgDir, "projects")

	for _, d := range []string{
		filepath.Join(agyDir, "conversations"),
		filepath.Join(agyDir, "annotations"),
		filepath.Join(agyDir, "brain"),
		projDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	cfg := &config.Config{
		MachineName:    name,
		GeminiDir:      rootDir,
		AntigravityDir: agyDir,
		ConfigDir:      cfgDir,
		RepoPath:       repoDir,
		RemoteURL:      bareRemote,
		Branch:         "main",
		BackupDir:      backDir,
		Roots:          roots,
		Sync: config.SyncOptions{
			IncludeStepOutputs:     false,
			MaxFileSizeMB:          40,
			KeepPreSyncBackups:     5,
			IncludeGlobalRules:     config.BoolPtr(true),
			IncludeGlobalSkills:    config.BoolPtr(true),
			IncludePluginsManifest: config.BoolPtr(true),
			IncludeMCPConfig:       config.BoolPtr(false),
		},
	}

	eng := NewEngine(cfg)
	eng.Mapper = pathmap.New(roots, osTarget)
	eng.RunningChecker = func(string) (*safety.RunningProcessInfo, error) { return nil, nil }
	eng.Out = os.Stdout
	eng.Err = os.Stderr

	return &machineEnv{
		engine:  eng,
		agyDir:  agyDir,
		cfgDir:  cfgDir,
		repoDir: repoDir,
		backDir: backDir,
		projDir: projDir,
	}
}

func configureRepoIdentity(t *testing.T, repoDir string) {
	t.Helper()
	for _, args := range [][]string{
		{"config", "user.name", "Test Bot"},
		{"config", "user.email", "bot@example.com"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}
}

func appendProtoStr(b []byte, num protowire.Number, s string) []byte {
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendBytes(b, []byte(s))
}

func appendProtoBytes(b []byte, num protowire.Number, v []byte) []byte {
	b = protowire.AppendTag(b, num, protowire.BytesType)
	return protowire.AppendBytes(b, v)
}

func seedConversation(t *testing.T, m *machineEnv, cid, title, projID, projName, folderURI, modTime, ftsKeyword string) {
	t.Helper()

	// Project JSON
	projDoc := map[string]any{
		"id":   projID,
		"name": projName,
		"projectResources": map[string]any{
			"resources": []map[string]any{{"folderUri": folderURI}},
		},
		"permissionGrants": map[string]any{"v2Migrated": true},
		"settings":         map[string]any{},
	}
	projBytes, _ := json.MarshalIndent(projDoc, "", "  ")
	if err := os.WriteFile(filepath.Join(m.projDir, projID+".json"), projBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// Conversation SQLite DB with trajectory_metadata_blob
	convDBPath := filepath.Join(m.agyDir, "conversations", cid+".db")
	db, err := sql.Open("sqlite", convDBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`
		CREATE TABLE steps (idx integer PRIMARY KEY, step_type integer NOT NULL DEFAULT 0);
		INSERT INTO steps (idx, step_type) VALUES (0, 1);
		CREATE TABLE trajectory_metadata_blob (id text DEFAULT "main" PRIMARY KEY, data blob);
	`); err != nil {
		t.Fatal(err)
	}
	var sub1 []byte
	sub1 = appendProtoStr(sub1, 1, folderURI)
	var trajBlob []byte
	trajBlob = appendProtoBytes(trajBlob, 1, sub1)
	trajBlob = appendProtoStr(trajBlob, 6, cid)
	trajBlob = appendProtoStr(trajBlob, 7, folderURI)
	trajBlob = appendProtoStr(trajBlob, 18, projID)
	if _, err := db.Exec(`INSERT INTO trajectory_metadata_blob(id, data) VALUES ('main', ?)`, trajBlob); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	// Annotation
	if err := os.WriteFile(filepath.Join(m.agyDir, "annotations", cid+".pbtxt"), []byte(`title:"`+title+`"`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Brain + transcript_full.jsonl + excluded steps dir
	logsDir := filepath.Join(m.agyDir, "brain", cid, ".system_generated", "logs")
	stepsDir := filepath.Join(m.agyDir, "brain", cid, ".system_generated", "steps", "1")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(stepsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	transcript := `{"step_index":0,"type":"USER_INPUT","created_at":"2026-12-08T10:00:00Z","content":"hola `+ftsKeyword+`"}` + "\n" +
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-12-08T10:00:05Z","model":"gemini-pro","content":"respuesta sobre `+ftsKeyword+`"}` + "\n"
	if err := os.WriteFile(filepath.Join(logsDir, "transcript_full.jsonl"), []byte(transcript), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stepsDir, "output.txt"), []byte("big step output"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Raw summary protobuf (9.1 = folderURI, 17 = trajBlob)
	var sub9 []byte
	sub9 = appendProtoStr(sub9, 1, folderURI)
	var rawSum []byte
	rawSum = appendProtoBytes(rawSum, 9, sub9)
	rawSum = appendProtoBytes(rawSum, 17, trajBlob)

	sum := &store.SummaryRecord{
		ConversationID:    cid,
		Title:             title,
		Preview:           "Preview " + title,
		StepCount:         5,
		LastModifiedTime:  modTime,
		WorkspaceURIs:     []string{folderURI},
		Status:            "CASCADE_RUN_STATUS_IDLE",
		ProjectID:         projID,
		LastUserInputTime: modTime,
		AppDataDir:        "antigravity",
	}
	sum.SetRawSummaryBytes(rawSum)

	fts := []store.FTSRow{
		{
			ConversationID:    cid,
			ChunkIndex:        -1,
			LastModifiedTime:  1796724000000000000,
			StepCount:         5,
			LastStepCreatedAt: 1796724000000000000,
			Title:             title,
			Workspace:         projName,
			Project:           projName,
		},
		{
			ConversationID: cid,
			ChunkIndex:     0,
			ChunkLastStep:  4,
			UserBody:       "hola " + ftsKeyword,
			AgentBody:      "respuesta sobre " + ftsKeyword,
		},
	}

	if err := store.MergeSummaries(filepath.Join(m.agyDir, "conversation_summaries.db"), []store.MergeItem{{Summary: sum, FTSRows: fts}}); err != nil {
		t.Fatal(err)
	}
}

func TestE2EGentooWindowsSyncProtocol(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmp := t.TempDir()
	bareRemote := filepath.Join(tmp, "github-remote.git")
	if out, err := exec.Command("git", "init", "--bare", bareRemote).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v (%s)", err, string(out))
	}

	gentoo := setupSimulatedMachine(t, filepath.Join(tmp, "gentoo"), "gentoo-main", "linux", bareRemote, map[string]string{
		"source": "/home/brian/Source",
	})
	windows := setupSimulatedMachine(t, filepath.Join(tmp, "windows"), "windows-box", "windows", bareRemote, map[string]string{
		"source": `C:\Users\brian\Source`,
	})

	// Gentoo has 2 conversations: g1 in proj-a (shared repo) and g2 in gentoo-only.
	g1 := "11111111-1111-4111-8111-111111111111"
	g2 := "22222222-2222-4222-8222-222222222222"
	seedConversation(t, gentoo, g1, "Gentoo Shared Proj", "proj-linux-a", "proj-a", "file:///home/brian/Source/proj-a", "2026-12-08 10:00:00+00:00", "gentooalpha")
	seedConversation(t, gentoo, g2, "Gentoo Exclusive", "proj-linux-only", "gentoo-only", "file:///home/brian/Source/gentoo-only", "2026-12-08 10:05:00+00:00", "gentoobeta")

	// Windows ALREADY has 2 different conversations: w1 in proj-a (under Windows UUID!) and w2 in win-only.
	w1 := "33333333-3333-4333-8333-333333333333"
	w2 := "44444444-4444-4444-8444-444444444444"
	seedConversation(t, windows, w1, "Windows Shared Proj", "proj-win-a", "proj-a", "file:///C:/Users/brian/Source/proj-a", "2026-12-08 10:10:00+00:00", "wincharlie")
	seedConversation(t, windows, w2, "Windows Exclusive", "proj-win-only", "win-only", "file:///C:/Users/brian/Source/win-only", "2026-12-08 10:15:00+00:00", "windelta")

	// Seed global rules, skills, installed plugins, and local mcp_config.json on both machines.
	tOld := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	tNew := time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)
	seedCustomization := func(m *machineEnv, ruleText string, ruleTime time.Time, skillName, pluginName, mcpCmd string) {
		t.Helper()
		rulePath := filepath.Join(m.engine.Cfg.GeminiDir, "GEMINI.md")
		skillPath := filepath.Join(m.cfgDir, "skills", skillName, "SKILL.md")
		cfgJSONPath := filepath.Join(m.cfgDir, "config.json")
		mcpPath := filepath.Join(m.cfgDir, "mcp_config.json")
		for _, p := range []string{rulePath, skillPath, cfgJSONPath, mcpPath} {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(rulePath, []byte(ruleText), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(rulePath, ruleTime, ruleTime); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(skillPath, []byte("---\nname: "+skillName+"\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cfgJSONPath, []byte(`{"plugins":{"`+pluginName+`":{"enabled":true,"installedFrom":{"id":"official/`+pluginName+`","marketplace":"official","version":"1.0.0"}}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mcpPath, []byte(`{"mcpServers":{"gopls":{"command":"`+mcpCmd+`"}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	seedCustomization(gentoo, "# Old Gentoo Global Rule\n", tOld, "gentoo-ebuild-overlay", "flutter", "/usr/bin/gopls")
	seedCustomization(windows, "# Newer Windows Global Rule\n", tNew, "win-helper", "superpowers", `C:\\Go\\bin\\gopls.exe`)

	// Safety test: Pull MUST refuse if Antigravity is running!
	windows.engine.RunningChecker = func(string) (*safety.RunningProcessInfo, error) {
		return &safety.RunningProcessInfo{PID: 1234, Reason: "daemon PID 1234 activo"}, nil
	}
	if _, err := windows.engine.Pull(PullOptions{SkipGit: true}); err == nil || !strings.Contains(err.Error(), "Antigravity está en ejecución") {
		t.Fatalf("expected running blocker error, got: %v", err)
	}
	windows.engine.RunningChecker = func(string) (*safety.RunningProcessInfo, error) { return nil, nil }

	// Step 1: Gentoo pushes first.
	if err := ensureCloneForTest(t, gentoo.repoDir, bareRemote); err != nil {
		t.Fatal(err)
	}
	pRep1, err := gentoo.engine.Push(PushOptions{})
	if err != nil {
		t.Fatalf("Gentoo Push failed: %v", err)
	}
	if len(pRep1.Exported) != 2 || !pRep1.Committed || !pRep1.Pushed {
		t.Fatalf("unexpected Gentoo Push report: %+v", pRep1)
	}
	// Verify excluded steps dir was NOT exported to repo brain.
	if _, err := os.Stat(filepath.Join(gentoo.repoDir, "conversations", g1, "brain", ".system_generated", "steps")); !os.IsNotExist(err) {
		t.Fatalf("steps dir should be excluded by default")
	}

	// Step 2: Windows pushes FIRST before pulling!
	if err := ensureCloneForTest(t, windows.repoDir, bareRemote); err != nil {
		t.Fatal(err)
	}
	pRep2, err := windows.engine.Push(PushOptions{})
	if err != nil {
		t.Fatalf("Windows Push failed: %v", err)
	}
	if len(pRep2.Exported) != 2 || !pRep2.Committed || !pRep2.Pushed {
		t.Fatalf("unexpected Windows Push report: %+v", pRep2)
	}

	// Step 3: Windows Pull --dry-run -> must report 2 imports, 2 skips, 1 project deduplicated, WITHOUT writing anything.
	dryRep, err := windows.engine.Pull(PullOptions{DryRun: true})
	if err != nil {
		t.Fatalf("Windows DryRun Pull failed: %v", err)
	}
	if dryRep.ImportedCount != 2 || dryRep.SkippedCount != 2 {
		t.Fatalf("DryRun counts: imported=%d skipped=%d, want 2/2", dryRep.ImportedCount, dryRep.SkippedCount)
	}
	if dryRep.ProjectPlan.IDRemap["proj-linux-a"] != "proj-win-a" {
		t.Fatalf("DryRun did not deduplicate proj-linux-a -> proj-win-a: %+v", dryRep.ProjectPlan.IDRemap)
	}
	if _, err := os.Stat(filepath.Join(windows.agyDir, "conversations", g1+".db")); !os.IsNotExist(err) {
		t.Fatalf("DryRun modified local filesystem!")
	}

	// Step 4: Controlled test pull --only <g1-prefix> on Windows.
	onlyRep, err := windows.engine.Pull(PullOptions{OnlyUUID: "11111111"})
	if err != nil {
		t.Fatalf("Windows OnlyUUID Pull failed: %v", err)
	}
	if onlyRep.ImportedCount != 1 || onlyRep.BackupPath == "" {
		t.Fatalf("unexpected OnlyUUID Pull report: %+v", onlyRep)
	}

	// Step 5: Full Pull on Windows (imports g2) & Full Pull on Gentoo (imports w1, w2).
	winFull, err := windows.engine.Pull(PullOptions{})
	if err != nil {
		t.Fatalf("Windows Full Pull failed: %v", err)
	}
	if winFull.ImportedCount != 1 {
		t.Fatalf("Windows Full Pull imported=%d, want 1 remaining", winFull.ImportedCount)
	}

	genFull, err := gentoo.engine.Pull(PullOptions{})
	if err != nil {
		t.Fatalf("Gentoo Full Pull failed: %v", err)
	}
	if genFull.ImportedCount != 2 || genFull.BackupPath == "" {
		t.Fatalf("Gentoo Full Pull report: %+v", genFull)
	}

	// Verify BOTH machines now have all 4 conversations, deduplicated proj-a, local URIs, and FTS5 search!
	assertMachineState(t, windows, []string{g1, g2, w1, w2}, "file:///C:/Users/brian/Source/proj-a", "proj-win-a", "proj-linux-a", []string{"gentooalpha", "gentoobeta", "wincharlie", "windelta"})
	assertMachineState(t, gentoo, []string{g1, g2, w1, w2}, "file:///home/brian/Source/proj-a", "proj-linux-a", "proj-win-a", []string{"gentooalpha", "gentoobeta", "wincharlie", "windelta"})

	// Verify 4 Markdown archive files exist in the repo.
	var mdCount int
	_ = filepath.WalkDir(filepath.Join(gentoo.repoDir, "archive"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".md") {
			mdCount++
		}
		return nil
	})
	if mdCount != 4 {
		t.Fatalf("expected 4 Markdown archive files, got %d", mdCount)
	}

	// Verify BOTH machines have BOTH skills, newer Windows GEMINI.md, untouched local mcp_config.json,
	// and customizations/plugins-installed.json recording both machines without writing into local plugins/.
	for _, env := range []*machineEnv{gentoo, windows} {
		ruleGot, err := os.ReadFile(filepath.Join(env.engine.Cfg.GeminiDir, "GEMINI.md"))
		if err != nil || string(ruleGot) != "# Newer Windows Global Rule\n" {
			t.Fatalf("%s GEMINI.md = %q (err=%v), want Newer Windows Global Rule", env.engine.Cfg.MachineName, string(ruleGot), err)
		}
		for _, sk := range []string{"gentoo-ebuild-overlay", "win-helper"} {
			if _, err := os.Stat(filepath.Join(env.cfgDir, "skills", sk, "SKILL.md")); err != nil {
				t.Fatalf("%s missing synced skill %s: %v", env.engine.Cfg.MachineName, sk, err)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(gentoo.repoDir, "customizations", "mcp_config.json")); !os.IsNotExist(err) {
		t.Fatalf("mcp_config.json should not be exported when include_mcp_config=false")
	}
	if _, err := os.Stat(filepath.Join(windows.cfgDir, "plugins", "flutter")); !os.IsNotExist(err) {
		t.Fatalf("plugins-installed.json must be informational only and never create local plugins/ dirs")
	}
	manBytes, err := os.ReadFile(filepath.Join(gentoo.repoDir, "customizations", "plugins-installed.json"))
	if err != nil {
		t.Fatalf("missing plugins-installed.json: %v", err)
	}
	var pMan customizations.PluginsManifest
	if err := json.Unmarshal(manBytes, &pMan); err != nil {
		t.Fatal(err)
	}
	if len(pMan.Machines["gentoo-main"]) != 1 || pMan.Machines["gentoo-main"][0].Name != "flutter" ||
		len(pMan.Machines["windows-box"]) != 1 || pMan.Machines["windows-box"][0].Name != "superpowers" {
		t.Fatalf("plugins-installed.json unexpected: %+v", pMan.Machines)
	}
}

func ensureCloneForTest(t *testing.T, repoDir, bareRemote string) error {
	t.Helper()
	cmd := exec.Command("git", "clone", bareRemote, repoDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		return err
	} else {
		_ = out
	}
	configureRepoIdentity(t, repoDir)
	return nil
}

func assertMachineState(t *testing.T, m *machineEnv, allIDs []string, wantSharedURI, wantSharedProjID, forbiddenDupProjID string, ftsTerms []string) {
	t.Helper()
	sums, err := store.ReadAllSummaries(filepath.Join(m.agyDir, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	if len(sums) != len(allIDs) {
		t.Fatalf("%s has %d summaries, want %d", m.engine.Cfg.MachineName, len(sums), len(allIDs))
	}
	for _, id := range allIDs {
		if _, ok := sums[id]; !ok {
			t.Fatalf("%s missing summary %s", m.engine.Cfg.MachineName, id)
		}
		if _, err := os.Stat(filepath.Join(m.agyDir, "conversations", id+".db")); err != nil {
			t.Fatalf("%s missing conversation DB %s: %v", m.engine.Cfg.MachineName, id, err)
		}
	}

	// Ensure shared project was NOT duplicated.
	if _, err := os.Stat(filepath.Join(m.projDir, forbiddenDupProjID+".json")); !os.IsNotExist(err) {
		t.Fatalf("%s created duplicate project %s.json", m.engine.Cfg.MachineName, forbiddenDupProjID)
	}

	// Verify trajectory_metadata_blob of imported shared conversation points to local URI and local project ID.
	sharedConvID := allIDs[0] // g1
	if m.engine.Cfg.MachineName == "gentoo-main" {
		sharedConvID = allIDs[2] // w1 imported into gentoo
	}
	sum := sums[sharedConvID]
	if sum.ProjectID != wantSharedProjID {
		t.Fatalf("%s conv %s ProjectID = %q, want %q", m.engine.Cfg.MachineName, sharedConvID, sum.ProjectID, wantSharedProjID)
	}
	if len(sum.WorkspaceURIs) != 1 || sum.WorkspaceURIs[0] != wantSharedURI {
		t.Fatalf("%s conv %s WorkspaceURIs = %v, want [%q]", m.engine.Cfg.MachineName, sharedConvID, sum.WorkspaceURIs, wantSharedURI)
	}

	// Verify trajectory_metadata_blob inside SQLite DB also holds local URI and local project ID.
	db, err := sql.Open("sqlite", filepath.Join(m.agyDir, "conversations", sharedConvID+".db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var blob []byte
	if err := db.QueryRow(`SELECT data FROM trajectory_metadata_blob WHERE id='main'`).Scan(&blob); err != nil {
		t.Fatal(err)
	}
	if err := protofix.ValidateWireFormat(blob); err != nil {
		t.Fatalf("invalid proto wire format: %v", err)
	}
	if !strings.Contains(string(blob), wantSharedURI) || !strings.Contains(string(blob), wantSharedProjID) {
		t.Fatalf("%s trajectory_metadata_blob not translated to %q / %q", m.engine.Cfg.MachineName, wantSharedURI, wantSharedProjID)
	}

	// Verify FTS5 MATCH works for all 4 keywords.
	sumDB, err := sql.Open("sqlite", filepath.Join(m.agyDir, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer sumDB.Close()
	for _, kw := range ftsTerms {
		var cnt int
		if err := sumDB.QueryRow(`SELECT count(*) FROM conversations_fts WHERE conversations_fts MATCH ?`, kw).Scan(&cnt); err != nil {
			t.Fatalf("FTS MATCH %q error: %v", kw, err)
		}
		if cnt != 1 {
			t.Fatalf("%s FTS MATCH %q count = %d, want 1", m.engine.Cfg.MachineName, kw, cnt)
		}
	}
}
