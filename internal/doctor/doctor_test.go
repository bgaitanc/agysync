package doctor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/i18n"
	"github.com/bgaitanc/agysync/internal/safety"
)

type stubGit struct {
	ver       string
	hasOrigin bool
}

func (s stubGit) CheckGitInstalled(context.Context) (string, error) { return s.ver, nil }
func (s stubGit) EnsureRepo(context.Context, string, string, string) error {
	return nil
}
func (s stubGit) HasRemote(context.Context, string, string) bool { return s.hasOrigin }
func (s stubGit) RemoteURL(context.Context, string, string) (string, error) {
	return "", nil
}
func (s stubGit) HasRemoteBranch(context.Context, string, string, string) (bool, error) {
	return false, nil
}
func (s stubGit) PullRebase(context.Context, string, string) error { return nil }
func (s stubGit) StageAndCommit(context.Context, string, string, string) (bool, error) {
	return false, nil
}
func (s stubGit) PushBranch(context.Context, string, string) error { return nil }
func (s stubGit) CommitAndPush(context.Context, string, string, string, bool) (bool, error) {
	return false, nil
}
func (s stubGit) CheckRemoteAccess(context.Context, string) error      { return nil }
func (s stubGit) StatusPorcelain(context.Context, string) (string, error) { return "", nil }

func TestRunMissingConfig(t *testing.T) {
	rep := Run(context.Background(), Options{
		ConfigPath: filepath.Join(t.TempDir(), "missing.yaml"),
		Translator: i18n.New(i18n.LocaleEn),
		Git:        stubGit{ver: "git version 2.40.0"},
	})
	if !rep.HasErrors {
		t.Fatalf("expected HasErrors for missing config: %+v", rep)
	}
	if len(rep.Checks) != 2 || rep.Checks[1].ID != "config" || rep.Checks[1].Severity != SeverityError {
		t.Fatalf("unexpected checks: %+v", rep.Checks)
	}
}

func TestRunDetectsRunningDaemonCorruptDBAndInvalidIgnore(t *testing.T) {
	tmp := t.TempDir()
	agyDir := filepath.Join(tmp, "antigravity")
	cfgDir := filepath.Join(tmp, "config")
	repoDir := filepath.Join(tmp, "repo")
	for _, d := range []string{
		filepath.Join(agyDir, "conversations"),
		filepath.Join(cfgDir, "projects"),
		repoDir,
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(agyDir, "conversations", "bad-conv.db"), []byte("not a sqlite database"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, ".agysyncignore"), []byte("[invalid_section]\nproject foo\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgPath := filepath.Join(tmp, "config.yaml")
	cfg := &config.Config{
		MachineName:    "test-box",
		Language:       "en",
		Color:          "never",
		GeminiDir:      tmp,
		AntigravityDir: agyDir,
		ConfigDir:      cfgDir,
		RepoPath:       repoDir,
		BackupDir:      filepath.Join(tmp, "backups"),
		Roots:          map[string]string{"home": tmp},
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	var streamed []CheckItem
	rep := Run(context.Background(), Options{
		ConfigPath: cfgPath,
		Translator: i18n.New(i18n.LocaleEn),
		Git:        stubGit{ver: "git version 2.40.0"},
		RunningChecker: func(string) (*safety.RunningProcessInfo, error) {
			return &safety.RunningProcessInfo{PID: 1234, FileName: "hub.json", ReasonKind: safety.ReasonActivePID}, nil
		},
		OnItem: func(it CheckItem) {
			streamed = append(streamed, it)
		},
	})

	if !rep.HasErrors || !rep.HasWarnings {
		t.Fatalf("expected both errors and warnings, got %+v", rep)
	}
	if len(streamed) != len(rep.Checks) {
		t.Fatalf("streamed %d items != report %d items", len(streamed), len(rep.Checks))
	}

	raw, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("marshal report: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"checks", "has_errors", "has_warnings"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing JSON key %q in %s", k, raw)
		}
	}

	foundDaemonWarn := false
	foundCorruptDB := false
	foundBadIgnore := false
	for _, c := range rep.Checks {
		if c.ID == "daemon" && c.Severity == SeverityWarn {
			foundDaemonWarn = true
		}
		if c.ID == "conv_db" && c.Severity == SeverityError {
			foundCorruptDB = true
		}
		if c.ID == "ignore_repo" && c.Severity == SeverityError {
			foundBadIgnore = true
		}
	}
	if !foundDaemonWarn || !foundCorruptDB || !foundBadIgnore {
		t.Fatalf("missing expected check results: daemon=%v corruptDB=%v badIgnore=%v checks=%+v",
			foundDaemonWarn, foundCorruptDB, foundBadIgnore, rep.Checks)
	}
}
