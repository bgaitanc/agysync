package syncer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/customizations"
	"github.com/bgaitanc/agysync/internal/ignore"
	"github.com/bgaitanc/agysync/internal/pathmap"
	"github.com/bgaitanc/agysync/internal/projects"
	"github.com/bgaitanc/agysync/internal/protofix"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/store"
	"github.com/bgaitanc/agysync/internal/tombstones"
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
	if _, err := windows.engine.Pull(PullOptions{SkipGit: true}); !errors.Is(err, ErrAntigravityRunning) {
		t.Fatalf("expected ErrAntigravityRunning, got: %v", err)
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

	// Step 3: Windows Pull --pretend -> must report 2 imports, 2 skips, 1 project deduplicated, WITHOUT writing anything.
	pretendRep, err := windows.engine.Pull(PullOptions{Pretend: true})
	if err != nil {
		t.Fatalf("Windows Pretend Pull failed: %v", err)
	}
	if pretendRep.ImportedCount != 2 || pretendRep.SkippedCount != 2 {
		t.Fatalf("Pretend counts: imported=%d skipped=%d, want 2/2", pretendRep.ImportedCount, pretendRep.SkippedCount)
	}
	if pretendRep.ProjectPlan.IDRemap["proj-linux-a"] != "proj-win-a" {
		t.Fatalf("Pretend did not deduplicate proj-linux-a -> proj-win-a: %+v", pretendRep.ProjectPlan.IDRemap)
	}
	if _, err := os.Stat(filepath.Join(windows.agyDir, "conversations", g1+".db")); !os.IsNotExist(err) {
		t.Fatalf("Pretend modified local filesystem!")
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

func TestE2ERenameAndTombstonePruneWithRestore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}

	tmp := t.TempDir()
	bareRemote := filepath.Join(tmp, "github-remote.git")
	if out, err := exec.Command("git", "init", "--bare", bareRemote).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v (%s)", err, string(out))
	}

	linux := setupSimulatedMachine(t, filepath.Join(tmp, "linux"), "linux-main", "linux", bareRemote, map[string]string{
		"source": "/home/brian/Source",
	})
	win := setupSimulatedMachine(t, filepath.Join(tmp, "windows"), "win-box", "windows", bareRemote, map[string]string{
		"source": `C:\Users\brian\Source`,
	})
	mac := setupSimulatedMachine(t, filepath.Join(tmp, "macos"), "mac-late", "darwin", bareRemote, map[string]string{
		"source": "/Users/brian/Source",
	})

	// Enable opt-in MCP config sync on all three machines for full coverage.
	for _, m := range []*machineEnv{linux, win, mac} {
		m.engine.Cfg.Sync.IncludeMCPConfig = config.BoolPtr(true)
	}

	cKeep := "11111111-1111-4111-8111-111111111111"
	cDrop := "22222222-2222-4222-8222-222222222222"
	cUnpushed := "99999999-9999-4999-8999-999999999999"

	tBase := time.Now().UTC().Add(-20 * time.Minute)
	modTimeStr := tBase.Format("2006-01-02 15:04:05.000000000+00:00")

	seedConversation(t, linux, cKeep, "Initial Chat Title", "proj-linux-shared", "Shared Old Name", "file:///home/brian/Source/shared", modTimeStr, "keepalpha")
	seedConversation(t, linux, cDrop, "To Delete Chat", "proj-linux-drop", "Drop Project", "file:///home/brian/Source/drop-proj", modTimeStr, "dropbeta")
	for _, p := range []string{
		filepath.Join(linux.agyDir, "annotations", cKeep+".pbtxt"),
		filepath.Join(linux.agyDir, "annotations", cDrop+".pbtxt"),
		filepath.Join(linux.projDir, "proj-linux-shared.json"),
		filepath.Join(linux.projDir, "proj-linux-drop.json"),
	} {
		_ = os.Chtimes(p, tBase, tBase)
	}

	// Windows already has the shared project under its own Windows UUID + local allow grants!
	winSharedProjPath := filepath.Join(win.projDir, "proj-win-shared.json")
	winSharedDoc := map[string]any{
		"id":   "proj-win-shared",
		"name": "Shared Old Name",
		"projectResources": map[string]any{
			"resources": []map[string]any{{"folderUri": "file:///C:/Users/brian/Source/shared"}},
		},
		"permissionGrants": map[string]any{
			"allow":      map[string]any{"commands": []string{"win-only-allow"}},
			"v2Migrated": true,
		},
	}
	winSharedBytes, _ := json.MarshalIndent(winSharedDoc, "", "  ")
	if err := os.WriteFile(winSharedProjPath, winSharedBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(winSharedProjPath, tBase, tBase)

	// Seed skills, GEMINI.md, mcp_config.json on Linux.
	mustWrite := func(p, content string, mtime time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(p, mtime, mtime)
	}
	mustWrite(filepath.Join(linux.engine.Cfg.GeminiDir, "GEMINI.md"), "# Global Rule\n", tBase)
	mustWrite(filepath.Join(linux.cfgDir, "mcp_config.json"), `{"mcpServers":{"demo":{}}}`, tBase)
	mustWrite(filepath.Join(linux.cfgDir, "skills", "skill-keep", "SKILL.md"), "keep skill", tBase)
	mustWrite(filepath.Join(linux.cfgDir, "skills", "skill-keep", "extra.txt"), "extra file", tBase)
	mustWrite(filepath.Join(linux.cfgDir, "skills", "skill-drop", "SKILL.md"), "drop skill", tBase)

	// 1. Initial sync: Linux pushes, then Windows & Mac clone and pull.
	if err := ensureCloneForTest(t, linux.repoDir, bareRemote); err != nil {
		t.Fatal(err)
	}
	if _, err := linux.engine.Push(PushOptions{}); err != nil {
		t.Fatalf("initial Linux push: %v", err)
	}
	if err := ensureCloneForTest(t, win.repoDir, bareRemote); err != nil {
		t.Fatal(err)
	}
	if err := ensureCloneForTest(t, mac.repoDir, bareRemote); err != nil {
		t.Fatal(err)
	}
	if _, err := win.engine.Pull(PullOptions{}); err != nil {
		t.Fatalf("initial Windows pull: %v", err)
	}
	if _, err := mac.engine.Pull(PullOptions{}); err != nil {
		t.Fatalf("initial Mac pull: %v", err)
	}

	// 2. Rename conversation title & annotation on Linux WITHOUT advancing last_modified_time,
	//    and rename the shared project on Linux.
	tRename := tBase.Add(5 * time.Minute)
	sumDBPath := filepath.Join(linux.agyDir, "conversation_summaries.db")
	sums, err := store.ReadAllSummaries(sumDBPath)
	if err != nil {
		t.Fatal(err)
	}
	keepSum := sums[cKeep]
	keepSum.Title = "Renamed Chat Title"
	// Deliberately keep keepSum.LastModifiedTime unchanged!
	if err := store.MergeSummaries(sumDBPath, []store.MergeItem{{Summary: keepSum}}); err != nil {
		t.Fatal(err)
	}
	mustWrite(filepath.Join(linux.agyDir, "annotations", cKeep+".pbtxt"), `title:"Renamed Chat Title"`, tRename)

	linuxSharedProjPath := filepath.Join(linux.projDir, "proj-linux-shared.json")
	rawShared, _ := os.ReadFile(linuxSharedProjPath)
	var sharedDoc map[string]any
	_ = json.Unmarshal(rawShared, &sharedDoc)
	sharedDoc["name"] = "Shared Renamed Project"
	updatedSharedBytes, _ := json.MarshalIndent(sharedDoc, "", "  ")
	mustWrite(linuxSharedProjPath, string(updatedSharedBytes), tRename)

	if _, err := linux.engine.Push(PushOptions{}); err != nil {
		t.Fatalf("rename push: %v", err)
	}
	winRenamePull, err := win.engine.Pull(PullOptions{})
	if err != nil {
		t.Fatalf("win rename pull: %v", err)
	}
	if winRenamePull.UpdatedCount != 1 {
		t.Fatalf("expected cKeep updated via title/annotation diff, got %+v", winRenamePull)
	}
	if len(winRenamePull.ProjectPlan.RenamedProjects) != 1 || winRenamePull.ProjectPlan.RenamedProjects[0].NewName != "Shared Renamed Project" {
		t.Fatalf("expected deduplicated project rename on Windows, got %+v", winRenamePull.ProjectPlan.RenamedProjects)
	}

	winSums, _ := store.ReadAllSummaries(filepath.Join(win.agyDir, "conversation_summaries.db"))
	if winSums[cKeep].Title != "Renamed Chat Title" {
		t.Fatalf("Windows cKeep title = %q, want Renamed Chat Title", winSums[cKeep].Title)
	}
	winAnnBytes, _ := os.ReadFile(filepath.Join(win.agyDir, "annotations", cKeep+".pbtxt"))
	if !strings.Contains(string(winAnnBytes), "Renamed Chat Title") {
		t.Fatalf("Windows annotation not updated: %q", string(winAnnBytes))
	}
	// Verify Windows local permissionGrants and folderUri were preserved after rename!
	var winProjAfter map[string]any
	winProjRaw, _ := os.ReadFile(winSharedProjPath)
	_ = json.Unmarshal(winProjRaw, &winProjAfter)
	if winProjAfter["name"] != "Shared Renamed Project" {
		t.Fatalf("Windows project name = %v, want Shared Renamed Project", winProjAfter["name"])
	}
	if !strings.Contains(string(winProjRaw), "win-only-allow") || !strings.Contains(string(winProjRaw), "file:///C:/Users/brian/Source/shared") {
		t.Fatalf("Windows project grants or folderUri were clobbered: %s", string(winProjRaw))
	}

	// 3. On Windows, create unpushed local conversation, project, and skill.
	seedConversation(t, win, cUnpushed, "Unpushed Windows Chat", "proj-win-unpushed", "Win Unpushed Proj", "file:///C:/Users/brian/Source/win-unpushed", modTimeStr, "unpushedomega")
	mustWrite(filepath.Join(win.cfgDir, "skills", "win-unpushed-skill", "SKILL.md"), "unpushed skill", tRename)

	// 4. On Linux, delete: cDrop conversation, proj-linux-shared (shared deduplicated project!),
	//    skill-drop, skill-keep/extra.txt, GEMINI.md, and mcp_config.json.
	if err := store.DeleteSummaries(sumDBPath, []string{cDrop}); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(linux.agyDir, "conversations", cDrop+".db"))
	_ = os.Remove(filepath.Join(linux.agyDir, "annotations", cDrop+".pbtxt"))
	_ = os.RemoveAll(filepath.Join(linux.agyDir, "brain", cDrop))
	_ = os.Remove(linuxSharedProjPath)
	_ = os.RemoveAll(filepath.Join(linux.cfgDir, "skills", "skill-drop"))
	_ = os.Remove(filepath.Join(linux.cfgDir, "skills", "skill-keep", "extra.txt"))
	_ = os.Remove(filepath.Join(linux.engine.Cfg.GeminiDir, "GEMINI.md"))
	_ = os.Remove(filepath.Join(linux.cfgDir, "mcp_config.json"))

	// 5. Pretend push --prune on Linux must not mutate repo.
	pretendPushPrune, err := linux.engine.Push(PushOptions{Pretend: true, Prune: true})
	if err != nil {
		t.Fatalf("pretend push --prune: %v", err)
	}
	if len(pretendPushPrune.PrunedConversations) != 1 || len(pretendPushPrune.PrunedProjects) != 1 || pretendPushPrune.Customizations == nil || len(pretendPushPrune.Customizations.PrunedSkills) != 1 || len(pretendPushPrune.Customizations.PrunedFiles) != 3 {
		t.Fatalf("unexpected pretend push --prune report: %+v cust=%+v", pretendPushPrune, pretendPushPrune.Customizations)
	}
	if _, err := os.Stat(filepath.Join(linux.repoDir, "conversations", cDrop, "summary.json")); err != nil {
		t.Fatalf("pretend push --prune deleted repo conversation!")
	}

	// 6. Real push --prune on Linux.
	pushPrune, err := linux.engine.Push(PushOptions{Prune: true})
	if err != nil {
		t.Fatalf("push --prune: %v", err)
	}
	if !pushPrune.Committed || !pushPrune.Pushed || pushPrune.PrunedTotal() != 6 {
		t.Fatalf("unexpected push --prune report: %+v total=%d", pushPrune, pushPrune.PrunedTotal())
	}
	if _, err := os.Stat(filepath.Join(linux.repoDir, "conversations", cDrop)); !os.IsNotExist(err) {
		t.Fatalf("repo conversation %s should be removed", cDrop)
	}
	if _, err := os.Stat(filepath.Join(linux.repoDir, tombstones.FileName)); err != nil {
		t.Fatalf("expected deletions.json in repo: %v", err)
	}
	// Verify archive .md for cDrop was removed.
	var foundDropMD bool
	_ = filepath.WalkDir(filepath.Join(linux.repoDir, "archive"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.Contains(d.Name(), cDrop[:8]) {
			foundDropMD = true
		}
		return nil
	})
	if foundDropMD {
		t.Fatalf("expected archived markdown for %s to be deleted", cDrop)
	}

	// 7. Zombie protection: Mac (which has NOT pulled yet and still has cDrop, shared proj, skill-drop, GEMINI.md, mcp_config.json)
	//    runs push WITHOUT --prune -> must NOT resurrect any tombstoned item!
	if _, err := mac.engine.Push(PushOptions{}); err != nil {
		t.Fatalf("mac push without prune: %v", err)
	}
	if _, err := os.Stat(filepath.Join(mac.repoDir, "conversations", cDrop)); !os.IsNotExist(err) {
		t.Fatalf("zombie cDrop resurrected by mac push!")
	}
	if _, err := os.Stat(filepath.Join(mac.repoDir, "customizations", "skills", "skill-drop")); !os.IsNotExist(err) {
		t.Fatalf("zombie skill-drop resurrected by mac push!")
	}

	// 8. Non-prune pull on Windows must leave everything untouched (strictly additive default).
	winPullNoPrune, err := win.engine.Pull(PullOptions{})
	if err != nil {
		t.Fatalf("win pull without prune: %v", err)
	}
	if winPullNoPrune.PrunedCount != 0 {
		t.Fatalf("non-prune pull should not prune anything: %+v", winPullNoPrune)
	}
	if _, err := os.Stat(filepath.Join(win.agyDir, "conversations", cDrop+".db")); err != nil {
		t.Fatalf("cDrop should still exist after non-prune pull")
	}

	// 9. Status on Windows should report pending prunes.
	st, err := win.engine.Status()
	if err != nil {
		t.Fatalf("win status: %v", err)
	}
	if st.PendingPruneConvs != 1 || st.PendingPruneProjects != 1 || st.PendingPruneSkills != 1 || st.PendingPruneFiles != 3 {
		t.Fatalf("unexpected pending prunes in status: conv=%d proj=%d skill=%d file=%d",
			st.PendingPruneConvs, st.PendingPruneProjects, st.PendingPruneSkills, st.PendingPruneFiles)
	}

	// 10. Pretend pull --prune on Windows must not delete anything on disk.
	winPretendPrune, err := win.engine.Pull(PullOptions{Pretend: true, Prune: true})
	if err != nil {
		t.Fatalf("win pretend pull --prune: %v", err)
	}
	if winPretendPrune.PrunedCount != 1 || len(winPretendPrune.ProjectPlan.PrunedProjects) != 1 || winPretendPrune.Customizations.PrunedCount != 4 {
		t.Fatalf("unexpected pretend pull --prune: %+v", winPretendPrune)
	}
	if _, err := os.Stat(filepath.Join(win.agyDir, "conversations", cDrop+".db")); err != nil {
		t.Fatalf("pretend pull --prune mutated disk")
	}

	// 11. Real pull --prune on Windows.
	winPrunePull, err := win.engine.Pull(PullOptions{Prune: true})
	if err != nil {
		t.Fatalf("win pull --prune: %v", err)
	}
	if winPrunePull.BackupPath == "" || winPrunePull.PrunedCount != 1 || winPrunePull.Customizations.PrunedCount != 4 {
		t.Fatalf("unexpected win pull --prune report: %+v", winPrunePull)
	}

	// Verify pruned items are gone on Windows.
	for _, gone := range []string{
		filepath.Join(win.agyDir, "conversations", cDrop+".db"),
		filepath.Join(win.agyDir, "annotations", cDrop+".pbtxt"),
		filepath.Join(win.agyDir, "brain", cDrop),
		winSharedProjPath,
		filepath.Join(win.cfgDir, "skills", "skill-drop"),
		filepath.Join(win.cfgDir, "skills", "skill-keep", "extra.txt"),
		filepath.Join(win.engine.Cfg.GeminiDir, "GEMINI.md"),
		filepath.Join(win.cfgDir, "mcp_config.json"),
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %q to be pruned", gone)
		}
	}

	// Verify Windows summaries DB integrity and unpushed data survival!
	winSumDB := filepath.Join(win.agyDir, "conversation_summaries.db")
	if err := store.CheckIntegrity(winSumDB); err != nil {
		t.Fatalf("win conversation_summaries.db integrity failed after prune: %v", err)
	}
	winSumsAfter, _ := store.ReadAllSummaries(winSumDB)
	if winSumsAfter[cDrop] != nil {
		t.Fatalf("cDrop summary should be removed")
	}
	if winSumsAfter[cKeep] == nil || winSumsAfter[cUnpushed] == nil {
		t.Fatalf("expected cKeep and unpushed cUnpushed to survive pull --prune: %+v", winSumsAfter)
	}
	if _, err := os.Stat(filepath.Join(win.projDir, "proj-win-unpushed.json")); err != nil {
		t.Fatalf("unpushed Windows project must survive pull --prune: %v", err)
	}
	if _, err := os.Stat(filepath.Join(win.cfgDir, "skills", "win-unpushed-skill", "SKILL.md")); err != nil {
		t.Fatalf("unpushed Windows skill must survive pull --prune: %v", err)
	}
	if _, err := os.Stat(filepath.Join(win.cfgDir, "skills", "skill-keep", "SKILL.md")); err != nil {
		t.Fatalf("skill-keep/SKILL.md must survive pull --prune: %v", err)
	}

	// 12. Restore pre-sync backup on Windows -> ALL pruned items must be restored!
	if err := safety.RestoreBackup(winPrunePull.BackupPath, true); err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}
	for _, restored := range []string{
		filepath.Join(win.agyDir, "conversations", cDrop+".db"),
		filepath.Join(win.agyDir, "annotations", cDrop+".pbtxt"),
		filepath.Join(win.agyDir, "brain", cDrop, ".system_generated", "logs", "transcript_full.jsonl"),
		winSharedProjPath,
		filepath.Join(win.cfgDir, "skills", "skill-drop", "SKILL.md"),
		filepath.Join(win.cfgDir, "skills", "skill-keep", "extra.txt"),
		filepath.Join(win.engine.Cfg.GeminiDir, "GEMINI.md"),
		filepath.Join(win.cfgDir, "mcp_config.json"),
	} {
		if _, err := os.Stat(restored); err != nil {
			t.Fatalf("expected %q to be restored from pre-sync backup: %v", restored, err)
		}
	}
	winSumsRestored, _ := store.ReadAllSummaries(winSumDB)
	if winSumsRestored[cDrop] == nil {
		t.Fatalf("expected cDrop summary restored from backup")
	}

	// 13. Resurrection test: if Mac edits cDrop with a newer timestamp and pushes,
	//     cDrop is re-exported and its tombstone is cleared.
	tFuture := time.Now().UTC().Add(10 * time.Minute)
	macDBPath := filepath.Join(mac.agyDir, "conversation_summaries.db")
	macSums, _ := store.ReadAllSummaries(macDBPath)
	macDrop := macSums[cDrop]
	macDrop.LastModifiedTime = tFuture.Format("2006-01-02 15:04:05.000000000+00:00")
	macDrop.StepCount = 9
	if err := store.MergeSummaries(macDBPath, []store.MergeItem{{Summary: macDrop}}); err != nil {
		t.Fatal(err)
	}
	macPushRes, err := mac.engine.Push(PushOptions{})
	if err != nil {
		t.Fatalf("mac resurrection push: %v", err)
	}
	if len(macPushRes.Exported) == 0 {
		t.Fatalf("expected newer edited cDrop to be re-exported")
	}
	if _, err := os.Stat(filepath.Join(mac.repoDir, "conversations", cDrop, "summary.json")); err != nil {
		t.Fatalf("expected resurrected cDrop in repo: %v", err)
	}
	tombsAfter, _, err := tombstones.Load(mac.repoDir)
	if err != nil {
		t.Fatal(err)
	}
	if _, stillTomb := tombsAfter.Conversations[cDrop]; stillTomb {
		t.Fatalf("expected tombstone for resurrected cDrop to be cleared")
	}
}

func TestEngineOnProgress(t *testing.T) {
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "remote.git")
	if out, err := exec.Command("git", "init", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v (%s)", err, string(out))
	}

	src := setupSimulatedMachine(t, filepath.Join(tmp, "src"), "linux-box", "linux", bare, map[string]string{
		"home": "/home/testuser",
	})
	dst := setupSimulatedMachine(t, filepath.Join(tmp, "dst"), "mac-box", "darwin", bare, map[string]string{
		"home": "/Users/testuser",
	})

	if err := os.MkdirAll(src.repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", "-b", "main", src.repoDir).CombinedOutput(); err != nil {
		if out2, err2 := exec.Command("git", "init", src.repoDir).CombinedOutput(); err2 != nil {
			t.Fatalf("git init: %v / %v (%s / %s)", err, err2, string(out), string(out2))
		}
	}
	configureRepoIdentity(t, src.repoDir)
	if out, err := exec.Command("git", "-C", src.repoDir, "remote", "add", "origin", bare).CombinedOutput(); err != nil {
		t.Fatalf("git remote add: %v (%s)", err, string(out))
	}

	seedConversation(t, src, "11111111-1111-1111-1111-111111111111", "Conv One", "proj-1", "Alpha", "file:///home/testuser/alpha", "2026-12-13 10:00:00.000000000+00:00", "alpha")
	seedConversation(t, src, "22222222-2222-2222-2222-222222222222", "Conv Two", "proj-1", "Alpha", "file:///home/testuser/alpha", "2026-12-13 10:05:00.000000000+00:00", "beta")

	var pushEvents []ProgressEvent
	src.engine.OnProgress = func(ev ProgressEvent) {
		pushEvents = append(pushEvents, ev)
	}
	if _, err := src.engine.Push(PushOptions{}); err != nil {
		t.Fatalf("Push failed: %v", err)
	}
	if len(pushEvents) == 0 {
		t.Fatalf("expected Push progress events")
	}
	var pushSteps []int
	for _, ev := range pushEvents {
		if strings.TrimSpace(ev.Message) == "" {
			t.Fatalf("empty Push progress message: %+v", ev)
		}
		if ev.Total > 0 {
			if ev.Total != 2 || ev.Current < 1 || ev.Current > 2 {
				t.Fatalf("unexpected Push step counter: %+v", ev)
			}
			pushSteps = append(pushSteps, ev.Current)
		}
	}
	if len(pushSteps) != 2 || pushSteps[0] != 1 || pushSteps[1] != 2 {
		t.Fatalf("expected Push step counters [1 2], got %v", pushSteps)
	}
	if pushEvents[len(pushEvents)-1].Message == "" {
		t.Fatalf("expected final Push progress message")
	}

	var statusEvents []ProgressEvent
	src.engine.OnProgress = func(ev ProgressEvent) {
		statusEvents = append(statusEvents, ev)
	}
	if _, err := src.engine.Status(); err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if len(statusEvents) < 3 {
		t.Fatalf("expected at least 3 Status progress events, got %d", len(statusEvents))
	}

	var mdEvents []ProgressEvent
	src.engine.OnProgress = func(ev ProgressEvent) {
		mdEvents = append(mdEvents, ev)
	}
	if _, err := src.engine.ExportMarkdownOnly(filepath.Join(tmp, "md-out"), "", false); err != nil {
		t.Fatalf("ExportMarkdownOnly failed: %v", err)
	}
	var mdSteps []int
	for _, ev := range mdEvents {
		if ev.Total > 0 {
			mdSteps = append(mdSteps, ev.Current)
		}
	}
	if len(mdSteps) != 2 || mdSteps[0] != 1 || mdSteps[1] != 2 {
		t.Fatalf("expected ExportMarkdownOnly step counters [1 2], got %v", mdSteps)
	}

	var pullEvents []ProgressEvent
	dst.engine.OnProgress = func(ev ProgressEvent) {
		pullEvents = append(pullEvents, ev)
	}
	if _, err := dst.engine.Pull(PullOptions{}); err != nil {
		t.Fatalf("Pull failed: %v", err)
	}
	var pullSteps []int
	for _, ev := range pullEvents {
		if strings.TrimSpace(ev.Message) == "" {
			t.Fatalf("empty Pull progress message: %+v", ev)
		}
		if ev.Total > 0 {
			if ev.Total != 2 || ev.Current < 1 || ev.Current > 2 {
				t.Fatalf("unexpected Pull step counter: %+v", ev)
			}
			pullSteps = append(pullSteps, ev.Current)
		}
	}
	if len(pullSteps) != 2 || pullSteps[0] != 1 || pullSteps[1] != 2 {
		t.Fatalf("expected Pull step counters [1 2], got %v", pullSteps)
	}
}

func seedGitFolderProject(t *testing.T, projDir, id, name, folderURI string, extraAllow bool) {
	t.Helper()
	pg := map[string]any{"v2Migrated": true}
	if extraAllow {
		pg["allow"] = []string{"read_file"}
	}
	doc := map[string]any{
		"id":   id,
		"name": name,
		"projectResources": map[string]any{
			"resources": []map[string]any{
				{"gitFolder": map[string]any{"folderUri": folderURI}},
			},
		},
		"permissionGrants": pg,
		"settings":         map[string]any{},
	}
	b, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(filepath.Join(projDir, id+".json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMergeProjectsAndCrossDeviceSync(t *testing.T) {
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v (%s)", err, string(out))
	}

	linuxRoots := map[string]string{"source": "/home/user/Source", "home": "/home/user"}
	winRoots := map[string]string{"source": `C:\Users\user\Source`, "home": `C:\Users\user`}

	linuxA := setupSimulatedMachine(t, filepath.Join(tmp, "linux-a"), "linux-a", "linux", bare, linuxRoots)
	srcID := "5ae3159f-764d-409e-ae5e-c6c28520a068"
	dstID := "9e6c5063-c60b-4c93-9706-2bbfbcf277a8"
	c1 := "54a6e623-8be2-4d2f-b983-d9446d91a18b"
	c2 := "5a04b7b5-b7b5-4051-a325-55433094d6b8"
	modT := "2026-12-09 07:31:05+00:00"

	seedConversation(t, linuxA, c1, "Initial Chat", srcID, "dup-app", "file:///home/user/Source/app/", modT, "initial")
	seedConversation(t, linuxA, c2, "Second Chat", dstID, "Org/dup-app", "file:///home/user/Source/app", modT, "second")
	// Rewrite project JSONs to use nested gitFolder.folderUri shape.
	seedGitFolderProject(t, linuxA.projDir, srcID, "dup-app", "file:///home/user/Source/app/", false)
	seedGitFolderProject(t, linuxA.projDir, dstID, "Org/dup-app", "file:///home/user/Source/app", true)
	if err := os.WriteFile(filepath.Join(linuxA.agyDir, "agyhub_summaries_proto.pb"), []byte("cache"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := ensureCloneForTest(t, linuxA.repoDir, bare); err != nil {
		t.Fatalf("ensureCloneForTest(linuxA) failed: %v", err)
	}
	if _, err := linuxA.engine.Push(PushOptions{}); err != nil {
		t.Fatalf("initial Push to remote failed: %v", err)
	}

	// Verify ListLocalProjects marks both gitFolder duplicates.
	items, err := linuxA.engine.ListLocalProjects()
	if err != nil {
		t.Fatalf("ListLocalProjects failed: %v", err)
	}
	if len(items) != 2 || !items[0].DuplicateFolder || !items[1].DuplicateFolder {
		t.Fatalf("expected 2 duplicate projects, got %+v", items)
	}

	// Running checker blocks real MergeProjects, allows pretend.
	linuxA.engine.RunningChecker = func(string) (*safety.RunningProcessInfo, error) {
		return &safety.RunningProcessInfo{PID: 42, FileName: "hub_test.json", ReasonKind: safety.ReasonActivePID}, nil
	}
	if _, err := linuxA.engine.MergeProjects(MergeProjectsOptions{Source: srcID, Target: dstID}); !errors.Is(err, ErrAntigravityRunning) {
		t.Fatalf("expected ErrAntigravityRunning, got %v", err)
	}
	pretendRep, err := linuxA.engine.MergeProjects(MergeProjectsOptions{Source: "5ae3159f", Target: "9e6c5063", NewName: "unified-app", Pretend: true})
	if err != nil {
		t.Fatalf("MergeProjects pretend failed: %v", err)
	}
	if len(pretendRep.MovedConversations) != 1 || pretendRep.MovedConversations[0].ID != c1 || !pretendRep.RenamedTarget {
		t.Fatalf("unexpected pretend report: %+v", pretendRep)
	}
	if _, err := os.Stat(filepath.Join(linuxA.projDir, srcID+".json")); err != nil {
		t.Fatalf("pretend must not delete source project: %v", err)
	}

	// Clone Machine B (Windows) BEFORE merge so it holds both duplicate projects and deduplicated dstID->srcID.
	winB := setupSimulatedMachine(t, filepath.Join(tmp, "win-b"), "win-b", "windows", bare, winRoots)
	if _, err := winB.engine.Pull(PullOptions{}); err != nil {
		t.Fatalf("winB initial Pull failed: %v", err)
	}
	configureRepoIdentity(t, winB.repoDir)

	// Clone Machine B2 (Windows) that already has its own native UUID ("win-native") for the same folder
	// alongside srcID (c1 -> srcID, c2 -> win-native).
	winB2 := setupSimulatedMachine(t, filepath.Join(tmp, "win-b2"), "win-b2", "windows", bare, winRoots)
	winNativeID := "win-native-1111-2222-3333-444444444444"
	seedConversation(t, winB2, c2, "Second Chat", winNativeID, "local-app", "file:///C:/Users/user/Source/app", modT, "second")
	seedGitFolderProject(t, winB2.projDir, winNativeID, "local-app", "file:///C:/Users/user/Source/app", true)
	seedConversation(t, winB2, c1, "Initial Chat", srcID, "dup-app", "file:///C:/Users/user/Source/app/", modT, "initial")
	seedGitFolderProject(t, winB2.projDir, srcID, "dup-app", "file:///C:/Users/user/Source/app/", false)
	if err := os.WriteFile(filepath.Join(winB2.agyDir, "agyhub_summaries_proto.pb"), []byte("cache"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Clone stale Machine C holding srcID BEFORE merge.
	linuxC := setupSimulatedMachine(t, filepath.Join(tmp, "linux-c"), "linux-c", "linux", bare, linuxRoots)
	if _, err := linuxC.engine.Pull(PullOptions{}); err != nil {
		t.Fatalf("linuxC initial Pull failed: %v", err)
	}
	configureRepoIdentity(t, linuxC.repoDir)

	// Now perform real MergeProjects on Machine A (with Antigravity closed).
	linuxA.engine.RunningChecker = func(string) (*safety.RunningProcessInfo, error) { return nil, nil }
	rep, err := linuxA.engine.MergeProjects(MergeProjectsOptions{
		Source:  "5ae3159f",
		Target:  "9e6c5063",
		NewName: "unified-app",
	})
	if err != nil {
		t.Fatalf("MergeProjects failed: %v", err)
	}
	if rep.BackupPath == "" || !rep.HubCacheRefreshed || !rep.RepoProjectRemoved || !rep.RepoTombstoneRecorded {
		t.Fatalf("unexpected merge report flags: %+v", rep)
	}
	if _, err := os.Stat(filepath.Join(linuxA.projDir, srcID+".json")); !os.IsNotExist(err) {
		t.Fatalf("source project should be deleted")
	}
	if _, err := os.Stat(filepath.Join(linuxA.agyDir, "agyhub_summaries_proto.pb")); !os.IsNotExist(err) {
		t.Fatalf("hub cache should be cleared")
	}

	// Check rewritten conversation_summaries.db + FTS5 + trajectory_metadata_blob.
	sums, err := store.ReadAllSummaries(filepath.Join(linuxA.agyDir, "conversation_summaries.db"))
	if err != nil {
		t.Fatal(err)
	}
	if sums[c1].ProjectID != dstID {
		t.Fatalf("c1 ProjectID = %q, want %q", sums[c1].ProjectID, dstID)
	}
	rawSum, _ := sums[c1].RawSummaryBytes()
	if strings.Contains(string(rawSum), srcID) || !strings.Contains(string(rawSum), dstID) {
		t.Fatalf("expected raw_summary rewritten from %s to %s", srcID, dstID)
	}
	for _, cid := range []string{c1, c2} {
		fts, _ := store.ReadFTSRows(filepath.Join(linuxA.agyDir, "conversation_summaries.db"), cid)
		if len(fts) == 0 || fts[0].Project != "unified-app" {
			t.Fatalf("expected FTS project=unified-app for %s, got %+v", cid, fts)
		}
	}
	convDB, err := sql.Open("sqlite", filepath.Join(linuxA.agyDir, "conversations", c1+".db"))
	if err != nil {
		t.Fatal(err)
	}
	var trajBlob []byte
	var stepCount int
	_ = convDB.QueryRow("SELECT data FROM trajectory_metadata_blob WHERE id='main'").Scan(&trajBlob)
	_ = convDB.QueryRow("SELECT count(*) FROM steps").Scan(&stepCount)
	_ = convDB.Close()
	if strings.Contains(string(trajBlob), srcID) || !strings.Contains(string(trajBlob), dstID) || stepCount != 1 {
		t.Fatalf("unexpected convDB state: hasSrc=%v hasDst=%v stepCount=%d",
			strings.Contains(string(trajBlob), srcID), strings.Contains(string(trajBlob), dstID), stepCount)
	}

	// Verify tombstone in deletions.json has MergedInto and NO FolderURIs.
	tombs, _, err := tombstones.Load(linuxA.repoDir)
	if err != nil {
		t.Fatal(err)
	}
	tomb, ok := tombs.Projects[srcID]
	if !ok || tomb.MergedInto != dstID || len(tomb.FolderURIs) != 0 {
		t.Fatalf("unexpected merge tombstone: %+v (ok=%v)", tomb, ok)
	}

	// Verify rollback via RestoreBackup restores source project, old summaries, and hub cache.
	if err := safety.RestoreBackup(rep.BackupPath, true); err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(linuxA.projDir, srcID+".json")); err != nil {
		t.Fatalf("expected source project restored after rollback: %v", err)
	}
	if _, err := os.Stat(filepath.Join(linuxA.agyDir, "agyhub_summaries_proto.pb")); err != nil {
		t.Fatalf("expected hub cache restored after rollback: %v", err)
	}
	restoredSums, _ := store.ReadAllSummaries(filepath.Join(linuxA.agyDir, "conversation_summaries.db"))
	if restoredSums[c1].ProjectID != srcID {
		t.Fatalf("expected c1 ProjectID restored to %s, got %s", srcID, restoredSums[c1].ProjectID)
	}

	// Re-apply merge and Push to remote; verify archive files moved to unified-app/ and old dirs cleaned.
	if _, err := linuxA.engine.MergeProjects(MergeProjectsOptions{Source: srcID, Target: dstID, NewName: "unified-app"}); err != nil {
		t.Fatalf("re-run MergeProjects failed: %v", err)
	}
	if _, err := linuxA.engine.Push(PushOptions{}); err != nil {
		t.Fatalf("post-merge Push failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(linuxA.repoDir, "archive", "dup-app")); !os.IsNotExist(err) {
		t.Fatalf("expected archive/dup-app removed")
	}
	if _, err := os.Stat(filepath.Join(linuxA.repoDir, "archive", "org-dup-app")); !os.IsNotExist(err) {
		t.Fatalf("expected archive/org-dup-app removed")
	}
	entries, err := os.ReadDir(filepath.Join(linuxA.repoDir, "archive", "unified-app"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("expected 2 markdown files in archive/unified-app, got %v (err=%v)", entries, err)
	}

	// Verify Machine B (Windows) — which had deduplicated dstID->srcID so both c1 and c2 pointed to srcID —
	// sees both flagged in RepoNewer via Status(), then Pull --prune recreates dstID, prunes srcID,
	// and reassigns both conversations to dstID.
	if _, err := exec.Command("git", "-C", winB.repoDir, "pull", "--rebase", "origin", "main").CombinedOutput(); err != nil {
		t.Fatalf("winB git pull failed: %v", err)
	}
	st, err := winB.engine.Status()
	if err != nil {
		t.Fatalf("winB Status failed: %v", err)
	}
	if len(st.RepoNewer) != 2 {
		t.Fatalf("expected c1 and c2 flagged in RepoNewer on winB, got %+v", st.RepoNewer)
	}
	pullRep, err := winB.engine.Pull(PullOptions{Prune: true, RefreshHubCache: true})
	if err != nil {
		t.Fatalf("winB Pull --prune failed: %v", err)
	}
	if pullRep.UpdatedCount != 2 {
		t.Fatalf("expected winB UpdatedCount=2, got %d", pullRep.UpdatedCount)
	}
	if _, err := os.Stat(filepath.Join(winB.projDir, srcID+".json")); !os.IsNotExist(err) {
		t.Fatalf("expected srcID pruned on winB")
	}
	if _, err := os.Stat(filepath.Join(winB.projDir, dstID+".json")); err != nil {
		t.Fatalf("expected dstID created on winB: %v", err)
	}
	winNames := projects.LocalProjectNames(winB.projDir)
	if winNames[dstID] != "unified-app" {
		t.Fatalf("expected dstID named unified-app on winB, got %q", winNames[dstID])
	}
	winSums, _ := store.ReadAllSummaries(filepath.Join(winB.agyDir, "conversation_summaries.db"))
	if winSums[c1].ProjectID != dstID || winSums[c2].ProjectID != dstID {
		t.Fatalf("expected c1 and c2 reassigned to %s on winB, got c1=%s c2=%s", dstID, winSums[c1].ProjectID, winSums[c2].ProjectID)
	}

	// Verify Machine B2 (Windows) — which already had its own native UUID ("win-native") alongside srcID —
	// sees ONLY c1 flagged in RepoNewer, prunes srcID, keeps & renames win-native (deduplicating dstID->win-native),
	// and reassigns c1 to win-native.
	oldMT := time.Now().UTC().Add(-5 * time.Minute)
	_ = os.Chtimes(filepath.Join(winB2.projDir, srcID+".json"), oldMT, oldMT)
	_ = os.Chtimes(filepath.Join(winB2.projDir, winNativeID+".json"), oldMT, oldMT)
	if out, err := exec.Command("git", "clone", bare, winB2.repoDir).CombinedOutput(); err != nil {
		t.Fatalf("winB2 git clone failed: %v (%s)", err, string(out))
	}
	st2, err := winB2.engine.Status()
	if err != nil {
		t.Fatalf("winB2 Status failed: %v", err)
	}
	if len(st2.RepoNewer) != 1 || st2.RepoNewer[0].ID != c1 {
		t.Fatalf("expected only c1 flagged in RepoNewer on winB2, got %+v", st2.RepoNewer)
	}
	pullRep2, err := winB2.engine.Pull(PullOptions{Prune: true, RefreshHubCache: true})
	if err != nil {
		t.Fatalf("winB2 Pull --prune failed: %v", err)
	}
	if pullRep2.UpdatedCount != 1 {
		t.Fatalf("expected winB2 UpdatedCount=1, got %d", pullRep2.UpdatedCount)
	}
	if _, err := os.Stat(filepath.Join(winB2.projDir, srcID+".json")); !os.IsNotExist(err) {
		t.Fatalf("expected srcID pruned on winB2")
	}
	if _, err := os.Stat(filepath.Join(winB2.projDir, winNativeID+".json")); err != nil {
		t.Fatalf("expected win-native preserved on winB2: %v", err)
	}
	if _, err := os.Stat(filepath.Join(winB2.projDir, dstID+".json")); !os.IsNotExist(err) {
		t.Fatalf("expected dstID deduplicated onto win-native on winB2 (not created)")
	}
	win2Names := projects.LocalProjectNames(winB2.projDir)
	if win2Names[winNativeID] != "unified-app" {
		t.Fatalf("expected win-native renamed to unified-app on winB2, got %q", win2Names[winNativeID])
	}
	win2Sums, _ := store.ReadAllSummaries(filepath.Join(winB2.agyDir, "conversation_summaries.db"))
	if win2Sums[c1].ProjectID != winNativeID || win2Sums[c2].ProjectID != winNativeID {
		t.Fatalf("expected c1 and c2 assigned to %s on winB2, got c1=%s c2=%s", winNativeID, win2Sums[c1].ProjectID, win2Sums[c2].ProjectID)
	}

	// Verify stale Machine C pushing without --prune does NOT resurrect srcID in repo.
	if _, err := linuxC.engine.Push(PushOptions{}); err != nil {
		t.Fatalf("linuxC Push failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(linuxC.repoDir, "projects", srcID+".json")); !os.IsNotExist(err) {
		t.Fatalf("stale Machine C must not resurrect merged srcID in repo")
	}
}

func TestAgysyncIgnoreEndToEndMultiOS(t *testing.T) {
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare failed: %v (%s)", err, string(out))
	}

	linuxRoots := map[string]string{"work": "/home/user/work", "home": "/home/user"}
	winRoots := map[string]string{"work": `C:\Users\user\work`, "home": `C:\Users\user`}

	linux := setupSimulatedMachine(t, filepath.Join(tmp, "linux"), "linux-box", "linux", bare, linuxRoots)
	win := setupSimulatedMachine(t, filepath.Join(tmp, "win"), "win-box", "windows", bare, winRoots)

	linEnv := ignore.NewEnv("linux", "linux-box", []string{"work"})
	winEnv := ignore.NewEnv("windows", "win-box", []string{"home"})
	bsdEnv := ignore.NewEnv("freebsd", "bsd-box", nil)
	linux.engine.EnvOverride = &linEnv
	win.engine.EnvOverride = &winEnv

	cShared := "11111111-1111-1111-1111-111111111111"
	cLinux := "22222222-2222-2222-2222-222222222222"
	cLinuxKeep := "33333333-3333-3333-3333-333333333333"
	cSecret := "44444444-4444-4444-4444-444444444444"
	modT := "2026-12-20 10:00:00+00:00"

	seedConversation(t, linux, cShared, "Shared Chat", "p-shared", "shared-app", "file:///home/user/work/shared-app", modT, "shared")
	seedConversation(t, linux, cLinux, "Linux Only Chat", "p-linux", "linux-tools", "file:///home/user/work/linux-tools", modT, "lin")
	seedConversation(t, linux, cLinuxKeep, "Cross Exception", "p-linux", "linux-tools", "file:///home/user/work/linux-tools", modT, "keep")
	seedConversation(t, linux, cSecret, "Retroactive Secret", "p-secret", "secret-proj", "file:///home/user/work/secret-proj", modT, "sec")

	// 1. Seed a linux-only skill and a secret skill.
	if err := os.MkdirAll(filepath.Join(linux.cfgDir, "skills", "linux-pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linux.cfgDir, "skills", "linux-pkg", "SKILL.md"), []byte("linux skill"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(linux.cfgDir, "skills", "secret-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(linux.cfgDir, "skills", "secret-skill", "SKILL.md"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Initial push WITHOUT .agysyncignore so cSecret/p-secret/secret-skill exist in repo (retroactive test).
	if err := ensureCloneForTest(t, linux.repoDir, bare); err != nil {
		t.Fatalf("ensureCloneForTest(linux): %v", err)
	}
	if _, err := linux.engine.Push(PushOptions{}); err != nil {
		t.Fatalf("initial push remote: %v", err)
	}

	// 3. Add .agysyncignore in repo covering [only:linux] (with !conv override) and [ignore] (retroactive).
	ignoreContent := `[only:linux]
project:linux-tools
skill:linux-pkg
!conv:` + cLinuxKeep[:8] + `

[ignore]
project:secret-proj
skill:secret-skill
`
	if err := os.WriteFile(filepath.Join(linux.repoDir, ignore.FileName), []byte(ignoreContent), 0o644); err != nil {
		t.Fatal(err)
	}
	// Push with only .agysyncignore changed must commit and push it.
	igPush, err := linux.engine.Push(PushOptions{})
	if err != nil {
		t.Fatalf("push .agysyncignore only failed: %v", err)
	}
	if !igPush.Committed || !igPush.Pushed {
		t.Fatalf("expected .agysyncignore-only push to commit & push, got %+v", igPush)
	}

	// 4. Windows clones and checks status & pull: linux-tools/cLinux/linux-pkg and secret-proj/cSecret are filtered.
	if out, err := exec.Command("git", "clone", bare, win.repoDir).CombinedOutput(); err != nil {
		t.Fatalf("win git clone: %v (%s)", err, string(out))
	}
	configureRepoIdentity(t, win.repoDir)

	winStatus, err := win.engine.Status()
	if err != nil {
		t.Fatalf("win Status: %v", err)
	}
	if winStatus.FilteredConvs != 2 || winStatus.FilteredProjects != 2 {
		t.Fatalf("unexpected win filtered counts: convs=%d projs=%d", winStatus.FilteredConvs, winStatus.FilteredProjects)
	}
	if winStatus.StaleIgnoredConvs != 1 || winStatus.StaleIgnoredProjects != 1 || winStatus.StaleIgnoredCust == 0 {
		t.Fatalf("expected stale [ignore] repo counts on win, got convs=%d projs=%d cust=%d",
			winStatus.StaleIgnoredConvs, winStatus.StaleIgnoredProjects, winStatus.StaleIgnoredCust)
	}

	winPull, err := win.engine.Pull(PullOptions{})
	if err != nil {
		t.Fatalf("win Pull: %v", err)
	}
	if winPull.ImportedCount != 2 { // cShared + cLinuxKeep (overridden by !conv)
		t.Fatalf("expected 2 imported on win (shared + !conv override), got %d", winPull.ImportedCount)
	}
	if _, err := os.Stat(filepath.Join(win.agyDir, "conversations", cLinux+".db")); !os.IsNotExist(err) {
		t.Fatalf("cLinux must not be pulled to windows")
	}
	if _, err := os.Stat(filepath.Join(win.agyDir, "conversations", cLinuxKeep+".db")); err != nil {
		t.Fatalf("!conv override cLinuxKeep must be pulled to windows: %v", err)
	}
	if _, err := os.Stat(filepath.Join(win.agyDir, "conversations", cSecret+".db")); !os.IsNotExist(err) {
		t.Fatalf("cSecret must not be pulled to windows")
	}
	if _, err := os.Stat(filepath.Join(win.cfgDir, "skills", "linux-pkg")); !os.IsNotExist(err) {
		t.Fatalf("linux-pkg skill must not be pulled to windows")
	}

	// 5. push --prune on Windows MUST protect [only:linux] and [ignore] items in repo (no deletions/tombstones).
	winPrune, err := win.engine.Push(PushOptions{Prune: true})
	if err != nil {
		t.Fatalf("win Push --prune: %v", err)
	}
	if winPrune.PrunedTotal() != 0 {
		t.Fatalf("push --prune on windows must NOT prune filtered items, got %+v", winPrune)
	}
	if _, err := os.Stat(filepath.Join(win.repoDir, "conversations", cLinux+".db")); err != nil {
		if _, err2 := os.Stat(filepath.Join(win.repoDir, "conversations", cLinux, "conversation.db")); err2 != nil {
			t.Fatalf("cLinux must remain protected in repo: %v", err2)
		}
	}
	if _, err := os.Stat(filepath.Join(win.repoDir, "projects", "p-linux.json")); err != nil {
		t.Fatalf("p-linux must remain protected in repo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(win.repoDir, "customizations", "skills", "linux-pkg")); err != nil {
		t.Fatalf("linux-pkg skill must remain protected in repo: %v", err)
	}

	// 6. Test pull --prune-ignored on Windows: simulate pre-existing local copies of cLinux + cSecret.
	//    pull --prune-ignored MUST remove out_of_scope (cLinux, p-linux, linux-pkg) after pre-sync backup,
	//    and MUST NOT remove [ignore] (cSecret, p-secret, secret-skill).
	seedConversation(t, win, cLinux, "Linux Only Chat", "p-linux", "linux-tools", `file:///C:/Users/user/work/linux-tools`, modT, "lin")
	seedConversation(t, win, cSecret, "Retroactive Secret", "p-secret", "secret-proj", `file:///C:/Users/user/work/secret-proj`, modT, "sec")
	if err := os.MkdirAll(filepath.Join(win.cfgDir, "skills", "linux-pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(win.cfgDir, "skills", "linux-pkg", "SKILL.md"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(win.cfgDir, "skills", "secret-skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(win.cfgDir, "skills", "secret-skill", "SKILL.md"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Plain pull --prune MUST NOT delete cLinux.
	if _, err := win.engine.Pull(PullOptions{Prune: true}); err != nil {
		t.Fatalf("win plain Pull --prune: %v", err)
	}
	if _, err := os.Stat(filepath.Join(win.agyDir, "conversations", cLinux+".db")); err != nil {
		t.Fatalf("plain pull --prune must not delete out_of_scope local conversation: %v", err)
	}

	// Explicit pull --prune-ignored cleans out_of_scope, creates backup, keeps [ignore].
	piRep, err := win.engine.Pull(PullOptions{PruneIgnored: true})
	if err != nil {
		t.Fatalf("win Pull --prune-ignored: %v", err)
	}
	if piRep.BackupPath == "" {
		t.Fatalf("expected pre-sync backup created on pull --prune-ignored")
	}
	if _, err := os.Stat(filepath.Join(win.agyDir, "conversations", cLinux+".db")); !os.IsNotExist(err) {
		t.Fatalf("cLinux should be removed locally by pull --prune-ignored")
	}
	if _, err := os.Stat(filepath.Join(win.projDir, "p-linux.json")); !os.IsNotExist(err) {
		t.Fatalf("p-linux should be removed locally by pull --prune-ignored")
	}
	if _, err := os.Stat(filepath.Join(win.cfgDir, "skills", "linux-pkg")); !os.IsNotExist(err) {
		t.Fatalf("linux-pkg should be removed locally by pull --prune-ignored")
	}
	if _, err := os.Stat(filepath.Join(win.agyDir, "conversations", cSecret+".db")); err != nil {
		t.Fatalf("[ignore] conversation cSecret MUST NOT be deleted locally by pull --prune-ignored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(win.projDir, "p-secret.json")); err != nil {
		t.Fatalf("[ignore] project p-secret MUST NOT be deleted locally by pull --prune-ignored: %v", err)
	}
	if _, err := os.Stat(filepath.Join(win.cfgDir, "skills", "secret-skill")); err != nil {
		t.Fatalf("[ignore] skill secret-skill MUST NOT be deleted locally by pull --prune-ignored: %v", err)
	}

	// 7. Test symmetric push --prune-ignored on Linux: removes ONLY [ignore] snapshots from repo,
	//    keeps local files untouched, creates NO tombstones, and preserves [only:linux] items.
	piPush, err := linux.engine.Push(PushOptions{PruneIgnored: true})
	if err != nil {
		t.Fatalf("linux Push --prune-ignored: %v", err)
	}
	if len(piPush.PrunedIgnoredConversations) != 1 || piPush.PrunedIgnoredConversations[0] != cSecret {
		t.Fatalf("expected only cSecret pruned-ignored from repo, got %+v", piPush.PrunedIgnoredConversations)
	}
	if len(piPush.PrunedIgnoredProjects) != 1 || piPush.PrunedIgnoredProjects[0] != "p-secret" {
		t.Fatalf("expected only p-secret pruned-ignored from repo, got %+v", piPush.PrunedIgnoredProjects)
	}
	if _, err := os.Stat(filepath.Join(linux.repoDir, "conversations", cSecret)); !os.IsNotExist(err) {
		t.Fatalf("expected cSecret removed from repo by push --prune-ignored")
	}
	if _, err := os.Stat(filepath.Join(linux.repoDir, "projects", "p-secret.json")); !os.IsNotExist(err) {
		t.Fatalf("expected p-secret removed from repo by push --prune-ignored")
	}
	if _, err := os.Stat(filepath.Join(linux.repoDir, "customizations", "skills", "secret-skill")); !os.IsNotExist(err) {
		t.Fatalf("expected secret-skill removed from repo by push --prune-ignored")
	}
	// Local copies on Linux MUST remain intact.
	if _, err := os.Stat(filepath.Join(linux.agyDir, "conversations", cSecret+".db")); err != nil {
		t.Fatalf("local cSecret must remain untouched on push --prune-ignored: %v", err)
	}
	// No tombstone created.
	tombs, _, err := tombstones.Load(linux.repoDir)
	if err != nil || !tombs.IsEmpty() {
		t.Fatalf("push --prune-ignored must not create tombstones, got %+v err=%v", tombs, err)
	}

	// 8. CheckIgnore simulated for FreeBSD.
	chk, err := linux.engine.CheckIgnore(CheckIgnoreOptions{EnvOverride: &bsdEnv})
	if err != nil {
		t.Fatalf("CheckIgnore freebsd: %v", err)
	}
	foundLinuxProj := false
	for _, it := range chk.Items {
		if it.Kind == "project" && it.ID == "p-linux" && it.Action == ignore.ActionOutOfScope {
			foundLinuxProj = true
		}
	}
	if !foundLinuxProj {
		t.Fatalf("expected p-linux out_of_scope on simulated freebsd, got %+v", chk.Items)
	}

	// 9. --no-ignore bypasses rules during Push/Status.
	stBypass, err := win.engine.StatusWithOptions(StatusOptions{NoIgnore: true})
	if err != nil {
		t.Fatalf("StatusWithOptions NoIgnore: %v", err)
	}
	if stBypass.FilteredConvs != 0 || stBypass.FilteredProjects != 0 {
		t.Fatalf("expected 0 filtered with NoIgnore=true, got %+v", stBypass)
	}

	// 10. Reject --prune-ignored combined with --only.
	if _, err := linux.engine.Push(PushOptions{PruneIgnored: true, OnlyUUID: cShared}); err == nil {
		t.Fatalf("expected error combining Push --prune-ignored with --only")
	}
	if _, err := win.engine.Pull(PullOptions{PruneIgnored: true, OnlyUUID: cShared}); err == nil {
		t.Fatalf("expected error combining Pull --prune-ignored with --only")
	}
}

type fakeGitClient struct {
	ensureCalls int
	pullCalls   int
	commitCalls int
	pushCalls   int
}

func (f *fakeGitClient) CheckGitInstalled(context.Context) (string, error) {
	return "git version fake", nil
}
func (f *fakeGitClient) EnsureRepo(context.Context, string, string, string) error {
	f.ensureCalls++
	return nil
}
func (f *fakeGitClient) HasRemote(context.Context, string, string) bool { return true }
func (f *fakeGitClient) RemoteURL(context.Context, string, string) (string, error) {
	return "https://example.com/repo.git", nil
}
func (f *fakeGitClient) HasRemoteBranch(context.Context, string, string, string) (bool, error) {
	return false, nil
}
func (f *fakeGitClient) PullRebase(context.Context, string, string) error {
	f.pullCalls++
	return nil
}
func (f *fakeGitClient) StageAndCommit(context.Context, string, string, string) (bool, error) {
	f.commitCalls++
	return true, nil
}
func (f *fakeGitClient) PushBranch(context.Context, string, string) error {
	f.pushCalls++
	return nil
}
func (f *fakeGitClient) CommitAndPush(ctx context.Context, repo, branch, msg string, doPush bool) (bool, error) {
	c, err := f.StageAndCommit(ctx, repo, branch, msg)
	if err != nil {
		return false, err
	}
	if doPush {
		if err := f.PushBranch(ctx, repo, branch); err != nil {
			return c, err
		}
	}
	return c, nil
}
func (f *fakeGitClient) CheckRemoteAccess(context.Context, string) error      { return nil }
func (f *fakeGitClient) StatusPorcelain(context.Context, string) (string, error) { return "", nil }

func TestPhase0ListConvsMultiUUIDEventsMockGitAndCancel(t *testing.T) {
	tmp := t.TempDir()
	bare := filepath.Join(tmp, "remote.git")
	if out, err := exec.Command("git", "init", "--bare", bare).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v (%s)", err, string(out))
	}
	home := filepath.Join(tmp, "home")
	m := setupSimulatedMachine(t, filepath.Join(tmp, "devbox"), "devbox", "linux", bare, map[string]string{
		"source": filepath.Join(home, "Projects"),
	})

	c1 := "11111111-1111-4111-8111-111111111111"
	c2 := "22222222-2222-4222-8222-222222222222"
	c3 := "33333333-3333-4333-8333-333333333333"
	folderURI := "file://" + filepath.ToSlash(filepath.Join(home, "Projects", "alpha"))
	seedConversation(t, m, c1, "First", "p-one", "Alpha", folderURI, "2026-01-01 10:00:00+00:00", "alphaone")
	seedConversation(t, m, c2, "Second", "p-one", "Alpha", folderURI, "2026-01-03 10:00:00+00:00", "alphatwo")
	seedConversation(t, m, c3, "Third", "p-one", "Alpha", folderURI, "2026-01-02 10:00:00+00:00", "alphathree")
	if err := os.WriteFile(filepath.Join(m.agyDir, "annotations", c1+".pbtxt"), []byte(`title:"First Renamed"`), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. ListLocalConversations sorts newest first and applies annotation override + project name.
	list, err := m.engine.ListLocalConversations()
	if err != nil {
		t.Fatalf("ListLocalConversations: %v", err)
	}
	if len(list) != 3 || list[0].ID != c2 || list[1].ID != c3 || list[2].ID != c1 {
		t.Fatalf("unexpected conversation order: %+v", list)
	}
	if list[2].Title != "First Renamed" || list[2].ProjectName != "Alpha" {
		t.Fatalf("expected annotation override and project name on c1, got %+v", list[2])
	}

	// 2. OnlyUUIDs rejects Prune/PruneIgnored.
	if _, err := m.engine.Push(PushOptions{Prune: true, OnlyUUIDs: []string{c1}}); err == nil {
		t.Fatalf("expected error combining Push Prune with OnlyUUIDs")
	}
	if _, err := m.engine.Pull(PullOptions{PruneIgnored: true, OnlyUUIDs: []string{c1}}); err == nil {
		t.Fatalf("expected error combining Pull PruneIgnored with OnlyUUIDs")
	}

	// 3. ExportMarkdownContext supports OnlyUUIDs.
	mdOut := filepath.Join(tmp, "md-export")
	written, err := m.engine.ExportMarkdownContext(context.Background(), ExportMarkdownOptions{
		OutDir:    mdOut,
		OnlyUUIDs: []string{c1[:8], c3},
	})
	if err != nil {
		t.Fatalf("ExportMarkdownContext: %v", err)
	}
	if len(written) != 2 {
		t.Fatalf("expected 2 markdown files exported, got %d: %v", len(written), written)
	}

	// 4. Push with mock Git client + ProgressEvent.Phase + OnWarning without duplicate Err lines.
	oversized := filepath.Join(m.agyDir, "brain", c1, "big.bin")
	if err := os.MkdirAll(filepath.Dir(oversized), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oversized, make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	m.engine.Cfg.Sync.MaxFileSizeMB = 0 // set manually in BrainOptions check below via direct call
	var errBuf bytes.Buffer
	var warnings []WarningEvent
	stats, err := SyncBrainToRepo(filepath.Join(m.agyDir, "brain", c1), filepath.Join(tmp, "dst-brain"), BrainOptions{
		MaxFileSizeBytes: 1024,
		OnWarning: func(code, msg, p string) {
			warnings = append(warnings, WarningEvent{Code: code, Message: msg, Path: p})
			errBuf.WriteString(msg + "\n")
		},
	}, &errBuf)
	if err != nil {
		t.Fatalf("SyncBrainToRepo: %v", err)
	}
	if stats.SkippedSize != 1 || len(warnings) != 1 || warnings[0].Code != "brain_oversized" {
		t.Fatalf("unexpected oversized warning state: stats=%+v warnings=%+v", stats, warnings)
	}
	if strings.Count(errBuf.String(), "\n") != 1 {
		t.Fatalf("expected exactly 1 warning line (no duplicate), got: %q", errBuf.String())
	}

	fg := &fakeGitClient{}
	var phases []string
	m.engine.Git = fg
	m.engine.OnProgress = func(ev ProgressEvent) {
		if ev.Phase != "" {
			phases = append(phases, ev.Phase)
		}
	}
	pushRep, err := m.engine.PushContext(context.Background(), PushOptions{OnlyUUIDs: []string{c1, c2}})
	if err != nil {
		t.Fatalf("PushContext with fake git: %v", err)
	}
	if len(pushRep.Exported) != 2 {
		t.Fatalf("expected 2 exported conversations, got %+v", pushRep.Exported)
	}
	if fg.ensureCalls != 1 || fg.pullCalls != 1 || fg.commitCalls != 1 || fg.pushCalls != 1 {
		t.Fatalf("unexpected fake git call counts: %+v", fg)
	}
	if len(phases) == 0 {
		t.Fatalf("expected structured ProgressEvent.Phase values")
	}

	// 5. Context cancellation stops cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := m.engine.StatusContext(ctx, StatusOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("StatusContext canceled err = %v, want context.Canceled", err)
	}
	if _, err := m.engine.PushContext(ctx, PushOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("PushContext canceled err = %v, want context.Canceled", err)
	}
	if _, err := m.engine.PullContext(ctx, PullOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("PullContext canceled err = %v, want context.Canceled", err)
	}
}
