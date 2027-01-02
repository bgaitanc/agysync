package app

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/safety"
	"github.com/bgaitanc/agysync/internal/syncer"
)

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v (%s)", args, err, strings.TrimSpace(string(out)))
	}
}

func TestOpLockRejectsConcurrentMutations(t *testing.T) {
	var lock OpLock
	release, err := lock.TryAcquire("push")
	if err != nil {
		t.Fatalf("first TryAcquire failed: %v", err)
	}
	if lock.ActiveOperation() != "push" {
		t.Fatalf("ActiveOperation = %q, want push", lock.ActiveOperation())
	}
	if _, err := lock.TryAcquire("pull"); !errors.Is(err, ErrOperationInProgress) {
		t.Fatalf("second TryAcquire err = %v, want ErrOperationInProgress", err)
	}
	release()
	if lock.ActiveOperation() != "" {
		t.Fatalf("ActiveOperation after release = %q, want empty", lock.ActiveOperation())
	}
}

func TestServiceInitConfigIgnoreBackupAndDoctor(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "agysync", "config.yaml")
	agyDir := filepath.Join(tmp, "gemini", "antigravity")
	cfgDir := filepath.Join(tmp, "gemini", "config")
	repoDir := filepath.Join(tmp, "repo")
	backupDir := filepath.Join(tmp, "backups")
	for _, d := range []string{agyDir, filepath.Join(cfgDir, "projects"), repoDir, backupDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	svc := NewService(Options{
		ConfigPath: cfgPath,
		Translator: i18n.New(i18n.LocaleEn),
		RunningChecker: func(string) (*safety.RunningProcessInfo, error) {
			return nil, nil
		},
	})

	// 1. Init config and verify backup_dir override keeps tests isolated.
	initRes, err := svc.Init(context.Background(), InitOptions{
		Language:       "en",
		MachineName:    "app-test-box",
		AntigravityDir: agyDir,
		ConfigDir:      cfgDir,
		RepoPath:       repoDir,
		Branch:         "main",
	}, Hooks{})
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if initRes.ConfigPath != cfgPath {
		t.Fatalf("Init ConfigPath = %q, want %q", initRes.ConfigPath, cfgPath)
	}
	if _, err := svc.SetConfig(context.Background(), "backup_dir", backupDir); err != nil {
		t.Fatalf("SetConfig backup_dir failed: %v", err)
	}

	// 2. Init a local git repo with origin and verify RemoteMismatch detection.
	runGitTest(t, repoDir, "init", "-b", "main")
	runGitTest(t, repoDir, "config", "user.name", "Test")
	runGitTest(t, repoDir, "config", "user.email", "test@example.com")
	runGitTest(t, repoDir, "remote", "add", "origin", "https://example.com/old.git")

	mut, err := svc.SetConfig(context.Background(), "remote_url", "https://example.com/new.git")
	if err != nil {
		t.Fatalf("SetConfig remote_url failed: %v", err)
	}
	if mut.RemoteMismatch == nil || mut.RemoteMismatch.GitURL != "https://example.com/old.git" {
		t.Fatalf("expected RemoteMismatch info, got %+v", mut.RemoteMismatch)
	}
	mutUnset, err := svc.UnsetConfig(context.Background(), "remote_url")
	if err != nil {
		t.Fatalf("UnsetConfig remote_url failed: %v", err)
	}
	if mutUnset.RemoteMismatch == nil || !mutUnset.RemoteMismatch.ConfigEmpty {
		t.Fatalf("expected ConfigEmpty RemoteMismatch on unset, got %+v", mutUnset.RemoteMismatch)
	}

	// 3. IgnoreInit, IgnoreRead, IgnoreSaveAndValidate (valid & invalid without overwriting).
	igPath, err := svc.IgnoreInit(true, false, "en")
	if err != nil {
		t.Fatalf("IgnoreInit local failed: %v", err)
	}
	if igPath != config.LocalIgnorePath(initRes.Config) {
		t.Fatalf("IgnoreInit path = %q, want %q", igPath, config.LocalIgnorePath(initRes.Config))
	}
	valRes, err := svc.IgnoreSaveAndValidate(true, "[ignore]\nproject:secret\n")
	if err != nil {
		t.Fatalf("IgnoreSaveAndValidate valid failed: %v", err)
	}
	if valRes.RuleCount != 1 {
		t.Fatalf("expected 1 rule, got %d", valRes.RuleCount)
	}
	if _, err := svc.IgnoreSaveAndValidate(true, "[bogus_section]\nproject:x\n"); err == nil {
		t.Fatalf("expected parse error for invalid .agysyncignore")
	}
	// Original valid content must remain intact after failed validation.
	readBack, err := svc.IgnoreRead(true)
	if err != nil {
		t.Fatalf("IgnoreRead failed: %v", err)
	}
	if !readBack.Exists || !strings.Contains(readBack.Content, "project:secret") {
		t.Fatalf("expected valid content preserved, got %+v", readBack)
	}

	// 4. Status and Doctor run cleanly.
	st, _, err := svc.Status(context.Background(), syncer.StatusOptions{}, Hooks{})
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if st.Running != nil {
		t.Fatalf("expected Running=nil, got %+v", st.Running)
	}
	docRep := svc.Doctor(context.Background(), DoctorOptions{}, Hooks{})
	if len(docRep.Checks) == 0 {
		t.Fatalf("expected doctor checks")
	}

	// 5. RestoreBackup blocks when Antigravity is running.
	runningSvc := NewService(Options{
		ConfigPath: cfgPath,
		Translator: i18n.New(i18n.LocaleEn),
		RunningChecker: func(string) (*safety.RunningProcessInfo, error) {
			return &safety.RunningProcessInfo{PID: 99, FileName: "hub.json", ReasonKind: safety.ReasonActivePID}, nil
		},
	})
	_, err = runningSvc.RestoreBackup(context.Background(), RestoreBackupOptions{Target: "latest"}, Hooks{})
	if !errors.Is(err, syncer.ErrAntigravityRunning) {
		t.Fatalf("RestoreBackup while running err = %v, want ErrAntigravityRunning", err)
	}
}
