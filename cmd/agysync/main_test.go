package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bgaitanc/agysync/internal/config"
)

func TestExtractGlobalFlagsBeforeAndAfterSubcommand(t *testing.T) {
	cfg1, lang1, rest1, err := extractGlobalFlags([]string{"--config", "/tmp/a.yaml", "--lang", "en", "status"})
	if err != nil || cfg1 != "/tmp/a.yaml" || lang1 != "en" || len(rest1) != 1 || rest1[0] != "status" {
		t.Fatalf("before subcommand failed: cfg=%q lang=%q rest=%v err=%v", cfg1, lang1, rest1, err)
	}

	cfg2, lang2, rest2, err := extractGlobalFlags([]string{"push", "--dry-run", "--config=/tmp/b.yaml", "--lang=es"})
	if err != nil || cfg2 != "/tmp/b.yaml" || lang2 != "es" || len(rest2) != 2 || rest2[0] != "push" || rest2[1] != "--dry-run" {
		t.Fatalf("after subcommand failed: cfg=%q lang=%q rest=%v err=%v", cfg2, lang2, rest2, err)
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
		"--lang", "es",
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

	loaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	if loaded.Language != "es" {
		t.Fatalf("init --lang es should persist language=es, got %q", loaded.Language)
	}

	// Config language = es -> Spanish output.
	t.Setenv(config.EnvLanguage, "")
	out.Reset()
	errOut.Reset()
	code = run([]string{"status", "--config", cfgPath}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "test-pc") || !strings.Contains(out.String(), "Equipo:") {
		t.Fatalf("status es failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// --lang en overrides config.yaml for that invocation WITHOUT mutating config.yaml.
	out.Reset()
	errOut.Reset()
	code = run([]string{"status", "--config", cfgPath, "--lang", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Machine: test-pc") {
		t.Fatalf("status --lang en failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	reloaded, err := config.Load(cfgPath)
	if err != nil || reloaded.Language != "es" {
		t.Fatalf("--lang on status must NOT modify config.yaml, got language=%q err=%v", reloaded.Language, err)
	}

	// AGYSYNC_LANG overrides config.yaml, and --lang overrides AGYSYNC_LANG.
	t.Setenv(config.EnvLanguage, "en")
	out.Reset()
	errOut.Reset()
	code = run([]string{"status", "--config", cfgPath}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Machine: test-pc") {
		t.Fatalf("status with AGYSYNC_LANG=en failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"status", "--config", cfgPath, "--lang", "es"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Equipo: test-pc") {
		t.Fatalf("status --lang es override AGYSYNC_LANG=en failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

func TestCLILanguageHelpAndErrors(t *testing.T) {
	var out, errOut bytes.Buffer

	code := run([]string{"--lang", "en", "--help"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Usage:") || !strings.Contains(out.String(), "Commands:") {
		t.Fatalf("--lang en --help failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"--lang", "es", "--help"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Uso:") || !strings.Contains(out.String(), "Comandos:") {
		t.Fatalf("--lang es --help failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"push", "--lang", "en", "--help"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(errOut.String(), "Export conversations") {
		t.Fatalf("push --lang en --help failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"--lang", "fr", "status"}, strings.NewReader(""), &out, &errOut)
	if code != 2 || !strings.Contains(errOut.String(), "fr") {
		t.Fatalf("invalid --lang should exit 2: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}
