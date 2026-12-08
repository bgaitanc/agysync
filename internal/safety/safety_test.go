package safety

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckAntigravityRunning(t *testing.T) {
	tmp := t.TempDir()
	daemonDir := filepath.Join(tmp, "daemon")
	if err := os.MkdirAll(daemonDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// No files -> not running
	info, err := CheckAntigravityRunning(tmp)
	if err != nil || info != nil {
		t.Fatalf("expected nil running info, got (%+v, %v)", info, err)
	}

	// Write current test process PID -> must detect running
	pidJSON := fmt.Sprintf(`{"pid": %d, "httpPort": 0}`, os.Getpid())
	if err := os.WriteFile(filepath.Join(daemonDir, "hub_test.json"), []byte(pidJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	info, err = CheckAntigravityRunning(tmp)
	if err != nil {
		t.Fatalf("CheckAntigravityRunning error: %v", err)
	}
	if info == nil || info.PID != os.Getpid() {
		t.Fatalf("expected PID %d detected, got %+v", os.Getpid(), info)
	}

	// Dead PID + closed port -> not running
	deadJSON := `{"pid": 99999999, "httpPort": 1}`
	if err := os.WriteFile(filepath.Join(daemonDir, "hub_test.json"), []byte(deadJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err = CheckAntigravityRunning(tmp)
	if err != nil || info != nil {
		t.Fatalf("expected nil for dead PID, got (%+v, %v)", info, err)
	}
}

func TestCreateAndRestoreBackup(t *testing.T) {
	tmp := t.TempDir()
	agyDir := filepath.Join(tmp, "antigravity")
	cfgDir := filepath.Join(tmp, "config")
	backupRoot := filepath.Join(tmp, "backups")

	mustWrite := func(p, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	sumPath := filepath.Join(agyDir, "conversation_summaries.db")
	conv1DB := filepath.Join(agyDir, "conversations", "uuid-1.db")
	conv1Brain := filepath.Join(agyDir, "brain", "uuid-1", "note.md")
	proj1 := filepath.Join(cfgDir, "projects", "p1.json")
	geminiMD := filepath.Join(filepath.Dir(cfgDir), "GEMINI.md")
	skill1 := filepath.Join(cfgDir, "skills", "skill-a", "SKILL.md")

	mustWrite(sumPath, "orig-summaries")
	mustWrite(conv1DB, "orig-conv1")
	mustWrite(conv1Brain, "orig-brain")
	mustWrite(proj1, `{"id":"p1"}`)
	mustWrite(geminiMD, "# orig global rule")
	mustWrite(skill1, "orig skill a")

	bp, _, err := CreatePreSyncBackup(backupRoot, agyDir, cfgDir, []string{"uuid-1", "uuid-new"}, 2)
	if err != nil {
		t.Fatalf("CreatePreSyncBackup failed: %v", err)
	}

	// Simulate pull modifying existing files and creating new ones
	mustWrite(sumPath, "modified-summaries")
	mustWrite(conv1DB, "modified-conv1")
	mustWrite(geminiMD, "# modified global rule")
	mustWrite(skill1, "modified skill a")
	newConvDB := filepath.Join(agyDir, "conversations", "uuid-new.db")
	newBrainDir := filepath.Join(agyDir, "brain", "uuid-new")
	newSkillDir := filepath.Join(cfgDir, "skills", "skill-new")
	mustWrite(newConvDB, "new-conv")
	mustWrite(filepath.Join(newBrainDir, "x.md"), "new-brain")
	mustWrite(filepath.Join(newSkillDir, "SKILL.md"), "new skill")

	if err := RecordCreatedPaths(bp, []string{newConvDB, newBrainDir, newSkillDir}); err != nil {
		t.Fatalf("RecordCreatedPaths failed: %v", err)
	}

	if err := RestoreBackup(bp, true); err != nil {
		t.Fatalf("RestoreBackup failed: %v", err)
	}

	gotSum, _ := os.ReadFile(sumPath)
	if string(gotSum) != "orig-summaries" {
		t.Fatalf("summaries not restored: %q", string(gotSum))
	}
	gotConv1, _ := os.ReadFile(conv1DB)
	if string(gotConv1) != "orig-conv1" {
		t.Fatalf("conv1 not restored: %q", string(gotConv1))
	}
	gotGemini, _ := os.ReadFile(geminiMD)
	if string(gotGemini) != "# orig global rule" {
		t.Fatalf("GEMINI.md not restored: %q", string(gotGemini))
	}
	gotSkill1, _ := os.ReadFile(skill1)
	if string(gotSkill1) != "orig skill a" {
		t.Fatalf("skill-a not restored: %q", string(gotSkill1))
	}
	if _, err := os.Stat(newConvDB); !os.IsNotExist(err) {
		t.Fatalf("expected newly created %q to be removed on restore", newConvDB)
	}
	if _, err := os.Stat(newBrainDir); !os.IsNotExist(err) {
		t.Fatalf("expected newly created %q to be removed on restore", newBrainDir)
	}
	if _, err := os.Stat(newSkillDir); !os.IsNotExist(err) {
		t.Fatalf("expected newly created %q to be removed on restore", newSkillDir)
	}
}
