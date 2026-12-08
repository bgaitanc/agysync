package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractConfigFlagBeforeAndAfterSubcommand(t *testing.T) {
	cfg1, rest1, err := extractConfigFlag([]string{"--config", "/tmp/a.yaml", "status"})
	if err != nil || cfg1 != "/tmp/a.yaml" || len(rest1) != 1 || rest1[0] != "status" {
		t.Fatalf("before subcommand failed: cfg=%q rest=%v err=%v", cfg1, rest1, err)
	}

	cfg2, rest2, err := extractConfigFlag([]string{"push", "--dry-run", "--config=/tmp/b.yaml"})
	if err != nil || cfg2 != "/tmp/b.yaml" || len(rest2) != 2 || rest2[0] != "push" || rest2[1] != "--dry-run" {
		t.Fatalf("after subcommand failed: cfg=%q rest=%v err=%v", cfg2, rest2, err)
	}
}

func TestCLIVersionAndNonInteractiveInit(t *testing.T) {
	var out, errOut bytes.Buffer
	code := run([]string{"version"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "agysync ") {
		t.Fatalf("version command failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "cfg.yaml")
	agyDir := filepath.Join(tmp, "antigravity")
	cfgDir := filepath.Join(tmp, "config")
	repoDir := filepath.Join(tmp, "repo")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cfgDir, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{
		"init",
		"--config", cfgPath,
		"--non-interactive",
		"--machine", "test-pc",
		"--antigravity-dir", agyDir,
		"--config-dir", cfgDir,
		"--repo-path", repoDir,
	}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("init failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("expected config file at %s: %v", cfgPath, err)
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"status", "--config", cfgPath}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "test-pc") {
		t.Fatalf("status failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}
