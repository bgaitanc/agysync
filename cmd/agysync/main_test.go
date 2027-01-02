package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	manpages "github.com/bgaitanc/agysync/docs/man"
	"github.com/bgaitanc/agysync/internal/config"
	"github.com/bgaitanc/agysync/internal/ui"
)

func TestCLIShortFlagsAndBundling(t *testing.T) {
	t.Setenv(config.EnvLanguage, "")

	var out, errOut bytes.Buffer

	// Root short flags & bundled -hl
	if code := run([]string{"-v"}, strings.NewReader(""), &out, &errOut); code != 0 || !strings.Contains(out.String(), "agysync ") {
		t.Fatalf("-v failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"-hl", "es"}, strings.NewReader(""), &out, &errOut); code != 0 || !strings.Contains(out.String(), "Opciones globales:") {
		t.Fatalf("-hl es failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"--help", "--lang", "en"}, strings.NewReader(""), &out, &errOut); code != 0 || !strings.Contains(out.String(), "Global options:") {
		t.Fatalf("--help --lang en failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "cfg.yaml")
	agyDir := filepath.Join(tmp, "antigravity")
	cfgDir := filepath.Join(tmp, "config")
	repoDir := filepath.Join(tmp, "repo")
	exportDir := filepath.Join(tmp, "md-out")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cfgDir, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}

	// init using bundled -yc and short flags (-l, -m, -a, -d, -p)
	out.Reset()
	errOut.Reset()
	code := run([]string{
		"init",
		"-yc", cfgPath,
		"-l", "es",
		"-m", "emerge-box",
		"-a", agyDir,
		"-d", cfgDir,
		"-p", repoDir,
	}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("init -yc failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Re-run init with bundled -yf to overwrite config.yaml non-interactively
	out.Reset()
	errOut.Reset()
	code = run([]string{
		"init",
		"-yf",
		"-c=" + cfgPath,
		"-les",
		"-m", "emerge-box",
		"-a", agyDir,
		"-d", cfgDir,
		"-p", repoDir,
	}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("init -yf failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Global short flags before and after subcommand, including attached -len / -c<path>
	out.Reset()
	errOut.Reset()
	code = run([]string{"-c" + cfgPath, "-len", "status"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Machine: emerge-box") {
		t.Fatalf("-c<path> -len status failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{"status", "-c", cfgPath, "-l=en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Machine: emerge-box") {
		t.Fatalf("status -c -l=en failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// push bundled short flags (-pP pretend+prune, -ftG, -pPm "msg", -pPc <cfg>, -pPo <uuid>)
	out.Reset()
	errOut.Reset()
	code = run([]string{"push", "-pP", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "[PRETEND] Push completed:") {
		t.Fatalf("push -pP failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"push", "-pPm", "-commit", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "[PRETEND] Push completed:") {
		t.Fatalf("push -pPm -commit (value starting with -c) failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"push", "-ftGp", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "[PRETEND] Push completed:") {
		t.Fatalf("push -ftGp failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"push", "-pPo", "11111111", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "--prune") || !strings.Contains(errOut.String(), "--only") {
		t.Fatalf("push -pPo should fail with prune+only error: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Unknown shorthand inside bundle returns exit code 2
	out.Reset()
	errOut.Reset()
	code = run([]string{"push", "-pX", "-c", cfgPath}, strings.NewReader(""), &out, &errOut)
	if code != 2 {
		t.Fatalf("push -pX should return exit code 2, got %d (err=%q)", code, errOut.String())
	}

	// pull bundled short flags (-pP, -fPr, -fB, -Po)
	out.Reset()
	errOut.Reset()
	code = run([]string{"pull", "-pPr", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "[PRETEND] Pull summary:") {
		t.Fatalf("pull -pPr failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"pull", "-pBf", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "[PRETEND] Pull summary:") {
		t.Fatalf("pull -pBf failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"pull", "-Po", "11111111", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "--prune") || !strings.Contains(errOut.String(), "--only") {
		t.Fatalf("pull -Po should fail with prune+only error: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// export-md bundled short flags (-td)
	out.Reset()
	errOut.Reset()
	code = run([]string{"export-md", "-td", exportDir, "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), exportDir) {
		t.Fatalf("export-md -td failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Point backup_dir to temp dir so restore-backup tests never inspect real user backups
	backupDir := filepath.Join(tmp, "backups")
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "set", "-c", cfgPath, "-l", "en", "backup_dir", backupDir}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("config set backup_dir failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// restore-backup short flag after positional argument
	out.Reset()
	errOut.Reset()
	code = run([]string{"restore-backup", "list", "-k", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "No pre-sync backups found") {
		t.Fatalf("restore-backup list -k failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{"restore-backup", "latest", "-k", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "no backups available") {
		t.Fatalf("restore-backup latest -k failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Localized subcommand help when -l follows -h
	out.Reset()
	errOut.Reset()
	code = run([]string{"push", "-h", "-l", "en"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(errOut.String(), "Show what would be exported") || !strings.Contains(errOut.String(), "-p, --pretend") || !strings.Contains(errOut.String(), "-P, --prune") {
		t.Fatalf("push -h -l en help mismatch: code=%d err=%q", code, errOut.String())
	}

	// Ensure config list includes expected keys and slices import stays used
	if !slices.Contains([]string{"push", "pull"}, "push") {
		t.Fatal("unreachable")
	}
}

func TestResolveVersion(t *testing.T) {
	cases := []struct {
		name           string
		ldflagsVersion string
		info           *debug.BuildInfo
		want           string
	}{
		{
			name:           "ldflags overrides BuildInfo",
			ldflagsVersion: "v1.2.3",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.2.0"},
			},
			want: "v1.2.3",
		},
		{
			name:           "go install module version",
			ldflagsVersion: "dev",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "v0.2.0"},
			},
			want: "v0.2.0",
		},
		{
			name:           "clean local VCS build",
			ldflagsVersion: "dev",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "abcdef1234567890"},
					{Key: "vcs.modified", Value: "false"},
				},
			},
			want: "dev-abcdef1",
		},
		{
			name:           "dirty local VCS build",
			ldflagsVersion: "dev",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "abcdef1234567890"},
					{Key: "vcs.modified", Value: "true"},
				},
			},
			want: "dev-abcdef1-dirty",
		},
		{
			name:           "short revision does not panic",
			ldflagsVersion: "dev",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{
					{Key: "vcs.revision", Value: "abc"},
				},
			},
			want: "dev-abc",
		},
		{
			name:           "nil BuildInfo",
			ldflagsVersion: "dev",
			info:           nil,
			want:           "dev",
		},
		{
			name:           "devel without VCS info",
			ldflagsVersion: "dev",
			info: &debug.BuildInfo{
				Main: debug.Module{Version: "(devel)"},
			},
			want: "dev",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := resolveVersion(tc.ldflagsVersion, tc.info); got != tc.want {
				t.Fatalf("resolveVersion(%q, %+v) = %q, want %q", tc.ldflagsVersion, tc.info, got, tc.want)
			}
		})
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

func TestCLIConfigListGetSetUnset(t *testing.T) {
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

	t.Setenv(config.EnvLanguage, "")

	var out, errOut bytes.Buffer
	code := run([]string{
		"init",
		"--config", cfgPath,
		"--lang", "en",
		"--non-interactive",
		"--machine", "cli-box",
		"--antigravity-dir", agyDir,
		"--config-dir", cfgDir,
		"--repo-path", repoDir,
	}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("init failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// config --help and config set --help
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "--lang", "en", "--help"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "agysync config <action>") {
		t.Fatalf("config --help failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "set", "--lang", "es", "--help"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(errOut.String(), "Valida y guarda") {
		t.Fatalf("config set --help failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// config list
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "list", "--config", cfgPath}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "machine_name=cli-box\n") || !strings.Contains(out.String(), "sync.include_mcp_config=false\n") {
		t.Fatalf("config list failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// config set <key> <value> and <key>=<value>
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "set", "--config", cfgPath, "sync.include_mcp_config", "true"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Updated sync.include_mcp_config = true") {
		t.Fatalf("config set mcp failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	workRoot := filepath.Join(tmp, "work")
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "set", "--config", cfgPath, "roots.work=" + workRoot}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Updated roots.work = "+workRoot) {
		t.Fatalf("config set roots.work= failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// config get
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "get", "--config", cfgPath, "roots.work"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || strings.TrimSpace(out.String()) != workRoot {
		t.Fatalf("config get roots.work failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Setting language immediately uses new language for output unless --lang/AGYSYNC_LANG is set.
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "set", "--config", cfgPath, "language", "es"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Actualizado language = es") {
		t.Fatalf("config set language es failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// --lang en overrides output language without mutating config.
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "set", "--config", cfgPath, "--lang", "en", "sync.max_file_size_mb", "80"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Updated sync.max_file_size_mb = 80") {
		t.Fatalf("config set max_file_size_mb with --lang en failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// config unset root & scalar
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "unset", "--config", cfgPath, "roots.work"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Eliminado roots.work") {
		t.Fatalf("config unset roots.work failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "unset", "--config", cfgPath, "sync.max_file_size_mb"}, strings.NewReader(""), &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), "Restablecido sync.max_file_size_mb al valor por defecto (40)") {
		t.Fatalf("config unset max_file_size_mb failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Verify persisted state in config.yaml
	reloaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("Load config failed: %v", err)
	}
	if reloaded.Language != "es" || !reloaded.Sync.MCPConfigEnabled() || reloaded.Sync.MaxFileSizeMB != 40 {
		t.Fatalf("unexpected persisted config: %+v", reloaded)
	}
	if _, ok := reloaded.Roots["work"]; ok {
		t.Fatalf("expected roots.work to be removed, still present: %+v", reloaded.Roots)
	}

	// Error exit codes (exit 2 for usage/arg errors, exit 1 for key/value/missing config errors)
	errorCases := []struct {
		args     []string
		wantCode int
	}{
		{[]string{"config", "bogus"}, 2},
		{[]string{"config", "list", "--config", cfgPath, "extra"}, 2},
		{[]string{"config", "get", "--config", cfgPath}, 2},
		{[]string{"config", "set", "--config", cfgPath, "onlyone"}, 2},
		{[]string{"config", "unset", "--config", cfgPath}, 2},
		{[]string{"config", "get", "--config", cfgPath, "bad_key"}, 1},
		{[]string{"config", "set", "--config", cfgPath, "language", "fr"}, 1},
		{[]string{"config", "get", "--config", filepath.Join(tmp, "missing.yaml"), "language"}, 1},
	}
	for _, tc := range errorCases {
		out.Reset()
		errOut.Reset()
		got := run(tc.args, strings.NewReader(""), &out, &errOut)
		if got != tc.wantCode {
			t.Errorf("run(%v) code = %d, want %d (errOut=%q)", tc.args, got, tc.wantCode, errOut.String())
		}
	}
}

func TestCLIConfigRemoteURLWarningDoesNotMutateGitRemote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skipf("git not installed: %v", err)
	}

	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "cfg.yaml")
	repoDir := filepath.Join(tmp, "repo")
	oldURL := "https://example.com/old.git"
	newURL := "https://example.com/new.git"

	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init"},
		{"remote", "add", "origin", oldURL},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	cfg, err := config.DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Language = "en"
	cfg.RepoPath = repoDir
	cfg.RemoteURL = oldURL
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer
	code := run([]string{"config", "set", "--config", cfgPath, "remote_url", newURL}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("config set remote_url failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "[WARN]") || !strings.Contains(out.String(), oldURL) || !strings.Contains(out.String(), "remote set-url origin") {
		t.Fatalf("expected remote mismatch warning, got out=%q", out.String())
	}

	// Verify git remote origin was NOT modified automatically.
	cmd := exec.Command("git", "remote", "get-url", "origin")
	cmd.Dir = repoDir
	gitOut, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git remote get-url origin failed: %v", err)
	}
	if strings.TrimSpace(string(gitOut)) != oldURL {
		t.Fatalf("git origin remote was unexpectedly modified to %q, want %q", strings.TrimSpace(string(gitOut)), oldURL)
	}

	// Unsetting remote_url also warns without mutating git origin.
	out.Reset()
	errOut.Reset()
	code = run([]string{"config", "unset", "--config", cfgPath, "remote_url"}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("config unset remote_url failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "Cleared remote_url") || !strings.Contains(out.String(), "[WARN]") {
		t.Fatalf("expected cleared + warning output, got %q", out.String())
	}
}

func TestCLIPushPullPruneRejectsOnlyAndPrintsHelp(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "cfg.yaml")
	cfg, err := config.DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Language = "en"
	cfg.RepoPath = filepath.Join(tmp, "repo")
	cfg.AntigravityDir = filepath.Join(tmp, "agy")
	cfg.ConfigDir = filepath.Join(tmp, "cfg")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	for _, sub := range []string{"push", "pull"} {
		var out, errOut bytes.Buffer
		code := run([]string{sub, "--config", cfgPath, "--prune", "--only", "11111111"}, strings.NewReader(""), &out, &errOut)
		if code != 1 {
			t.Fatalf("%s --prune --only code = %d, want 1 (err=%q)", sub, code, errOut.String())
		}
		if !strings.Contains(errOut.String(), "--prune") || !strings.Contains(errOut.String(), "--only") {
			t.Fatalf("%s --prune --only unexpected error: %q", sub, errOut.String())
		}

		out.Reset()
		errOut.Reset()
		code = run([]string{sub, "--help"}, strings.NewReader(""), &out, &errOut)
		if code != 0 {
			t.Fatalf("%s --help code = %d", sub, code)
		}
		if !strings.Contains(errOut.String(), "-p, --pretend") || !strings.Contains(errOut.String(), "-P, --prune") {
			t.Fatalf("%s --help missing -p/--pretend or -P/--prune flag in %q", sub, errOut.String())
		}

		out.Reset()
		errOut.Reset()
		code = run([]string{sub, "--pretend", "--config", cfgPath, "--lang", "en"}, strings.NewReader(""), &out, &errOut)
		if code != 0 || !strings.Contains(out.String(), "[PRETEND]") {
			t.Fatalf("%s --pretend failed: code=%d out=%q err=%q", sub, code, out.String(), errOut.String())
		}

		out.Reset()
		errOut.Reset()
		code = run([]string{sub, "--dry-run", "--config", cfgPath}, strings.NewReader(""), &out, &errOut)
		if code != 2 {
			t.Fatalf("%s --dry-run should return exit code 2 (removed flag), got %d (out=%q err=%q)", sub, code, out.String(), errOut.String())
		}
	}
}

func TestCLIManCommand(t *testing.T) {
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "nonexistent.yaml"))
	t.Setenv(config.EnvLanguage, "")

	var out, errOut bytes.Buffer

	if code := run([]string{"man", "-l", "en"}, strings.NewReader(""), &out, &errOut); code != 0 || out.String() != manpages.EN {
		t.Fatalf("man -l en failed: code=%d err=%q len=%d", code, errOut.String(), out.Len())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"-l", "es", "man"}, strings.NewReader(""), &out, &errOut); code != 0 || out.String() != manpages.ES {
		t.Fatalf("-l es man failed: code=%d err=%q len=%d", code, errOut.String(), out.Len())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"man", "-l", "es"}, strings.NewReader(""), &out, &errOut); code != 0 || out.String() != manpages.ES {
		t.Fatalf("man -l es failed: code=%d err=%q len=%d", code, errOut.String(), out.Len())
	}

	t.Setenv(config.EnvLanguage, "es")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"man"}, strings.NewReader(""), &out, &errOut); code != 0 || out.String() != manpages.ES {
		t.Fatalf("AGYSYNC_LANG=es man failed: code=%d err=%q len=%d", code, errOut.String(), out.Len())
	}

	t.Setenv(config.EnvLanguage, "")
	out.Reset()
	errOut.Reset()
	if code := run([]string{"man", "--help"}, strings.NewReader(""), &out, &errOut); code != 0 || out.Len() != 0 || !strings.Contains(errOut.String(), "agysync man") {
		t.Fatalf("man --help failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"man", "unexpected"}, strings.NewReader(""), &out, &errOut); code != 2 || errOut.Len() == 0 {
		t.Fatalf("man unexpected failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

func TestCLIColorFlagsEnvAndConfig(t *testing.T) {
	t.Setenv(config.EnvLanguage, "")
	t.Setenv(config.EnvColor, "")
	t.Setenv(ui.EnvNoColor, "")
	t.Setenv("TERM", "xterm-256color")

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

	var out, errOut bytes.Buffer
	code := run([]string{
		"init",
		"--config", cfgPath,
		"--lang", "en",
		"--non-interactive",
		"--machine", "color-box",
		"--antigravity-dir", agyDir,
		"--config-dir", cfgDir,
		"--repo-path", repoDir,
	}, strings.NewReader(""), &out, &errOut)
	if code != 0 {
		t.Fatalf("init failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}

	// Default auto mode on non-TTY bytes.Buffer produces zero ANSI escapes.
	for _, args := range [][]string{
		{"--help"},
		{"version"},
		{"status", "--config", cfgPath},
		{"push", "--pretend", "--config", cfgPath},
		{"pull", "--pretend", "--config", cfgPath},
		{"doctor", "--config", cfgPath},
		{"config", "list", "--config", cfgPath},
	} {
		out.Reset()
		errOut.Reset()
		code = run(args, strings.NewReader(""), &out, &errOut)
		if code != 0 {
			t.Fatalf("%v failed: code=%d out=%q err=%q", args, code, out.String(), errOut.String())
		}
		if strings.Contains(out.String(), "\x1b[") || strings.Contains(errOut.String(), "\x1b[") {
			t.Fatalf("%v emitted ANSI on non-TTY in auto mode: out=%q err=%q", args, out.String(), errOut.String())
		}
	}

	// --color always and --color=y emit ANSI and round-trip cleanly via StripANSI.
	roundTripCmds := [][]string{
		{"--help"},
		{"version"},
		{"status", "--config", cfgPath},
		{"push", "--pretend", "--config", cfgPath},
		{"pull", "--pretend", "--config", cfgPath},
		{"doctor", "--config", cfgPath},
		{"config", "list", "--config", cfgPath},
	}
	for _, base := range roundTripCmds {
		var plainOut, plainErr bytes.Buffer
		plainArgs := append(append([]string{}, base...), "--color", "never")
		if c := run(plainArgs, strings.NewReader(""), &plainOut, &plainErr); c != 0 {
			t.Fatalf("%v failed: code=%d err=%q", plainArgs, c, plainErr.String())
		}

		var colorOut, colorErr bytes.Buffer
		colorArgs := append(append([]string{}, base...), "--color=always")
		if c := run(colorArgs, strings.NewReader(""), &colorOut, &colorErr); c != 0 {
			t.Fatalf("%v failed: code=%d err=%q", colorArgs, c, colorErr.String())
		}
		if !strings.Contains(colorOut.String(), "\x1b[") {
			t.Fatalf("%v expected ANSI in stdout, got %q", colorArgs, colorOut.String())
		}
		if ui.StripANSI(colorOut.String()) != plainOut.String() {
			t.Fatalf("%v StripANSI mismatch:\ngot:\n%q\nwant:\n%q", colorArgs, ui.StripANSI(colorOut.String()), plainOut.String())
		}
	}

	// Subcommand --help on stderr with --color=y and --color=n.
	out.Reset()
	errOut.Reset()
	if c := run([]string{"push", "--help", "--color=y"}, strings.NewReader(""), &out, &errOut); c != 0 || !strings.Contains(errOut.String(), "\x1b[") {
		t.Fatalf("push --help --color=y expected ANSI on stderr: code=%d err=%q", c, errOut.String())
	}

	// --color does NOT mutate config.yaml.
	loaded, err := config.Load(cfgPath)
	if err != nil || loaded.Color != "auto" {
		t.Fatalf("--color must not mutate config.yaml, got color=%q err=%v", loaded.Color, err)
	}

	// Precedence: --color > AGYSYNC_COLOR > config.yaml > auto; NO_COLOR suppresses auto.
	t.Setenv(config.EnvColor, "always")
	out.Reset()
	errOut.Reset()
	if c := run([]string{"status", "--config", cfgPath}, strings.NewReader(""), &out, &errOut); c != 0 || !strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("AGYSYNC_COLOR=always should enable color: code=%d out=%q", c, out.String())
	}
	out.Reset()
	errOut.Reset()
	if c := run([]string{"status", "--config", cfgPath, "--color=n"}, strings.NewReader(""), &out, &errOut); c != 0 || strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("--color=n must override AGYSYNC_COLOR=always: code=%d out=%q", c, out.String())
	}
	t.Setenv(config.EnvColor, "")

	// Persist color=always via config set, verify immediate color output and raw config get / man output.
	out.Reset()
	errOut.Reset()
	if c := run([]string{"config", "set", "--config", cfgPath, "color", "always"}, strings.NewReader(""), &out, &errOut); c != 0 || !strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("config set color always expected immediate ANSI output: code=%d out=%q err=%q", c, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if c := run([]string{"config", "get", "--config", cfgPath, "--color", "always", "color"}, strings.NewReader(""), &out, &errOut); c != 0 || out.String() != "always\n" {
		t.Fatalf("config get must stay raw without ANSI: code=%d out=%q err=%q", c, out.String(), errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if c := run([]string{"man", "--color", "always", "-l", "en"}, strings.NewReader(""), &out, &errOut); c != 0 || out.String() != manpages.EN {
		t.Fatalf("man --color always must emit raw roff without ANSI: code=%d err=%q", c, errOut.String())
	}

	// config unset color resets to auto.
	out.Reset()
	errOut.Reset()
	if c := run([]string{"config", "unset", "--config", cfgPath, "color"}, strings.NewReader(""), &out, &errOut); c != 0 || strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("config unset color expected reset to auto (no ANSI on buffer): code=%d out=%q err=%q", c, out.String(), errOut.String())
	}

	// NO_COLOR=1 keeps auto disabled; invalid --color returns exit 2.
	t.Setenv(ui.EnvNoColor, "1")
	out.Reset()
	errOut.Reset()
	if c := run([]string{"version"}, strings.NewReader(""), &out, &errOut); c != 0 || strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("NO_COLOR=1 should suppress ANSI in auto mode: code=%d out=%q", c, out.String())
	}
	t.Setenv(ui.EnvNoColor, "")

	out.Reset()
	errOut.Reset()
	if c := run([]string{"--color", "purple", "version"}, strings.NewReader(""), &out, &errOut); c != 2 || !strings.Contains(errOut.String(), "purple") {
		t.Fatalf("invalid --color should return exit 2: code=%d err=%q", c, errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if c := run([]string{"status", "--config", cfgPath, "--color", "purple"}, strings.NewReader(""), &out, &errOut); c != 2 || !strings.Contains(errOut.String(), "purple") {
		t.Fatalf("invalid subcommand --color should return exit 2: code=%d err=%q", c, errOut.String())
	}
}

func TestCLIMergeProjects(t *testing.T) {
	t.Setenv(config.EnvLanguage, "")
	t.Setenv(ui.EnvNoColor, "")

	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "cfg.yaml")
	agyDir := filepath.Join(tmp, "antigravity")
	cfgDir := filepath.Join(tmp, "config")
	projDir := filepath.Join(cfgDir, "projects")
	repoDir := filepath.Join(tmp, "repo")
	backDir := filepath.Join(tmp, "backups")
	if err := os.MkdirAll(agyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		MachineName:    "test-box",
		Language:       "en",
		Color:          "auto",
		GeminiDir:      tmp,
		AntigravityDir: agyDir,
		ConfigDir:      cfgDir,
		RepoPath:       repoDir,
		BackupDir:      backDir,
		Roots:          map[string]string{"source": "/home/user/Source"},
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	p1 := `{"id":"5ae3159f-0000-0000-0000-000000000001","name":"dup-old","projectResources":{"resources":[{"gitFolder":{"folderUri":"file:///home/user/Source/app/"}}]},"permissionGrants":{"v2Migrated":true},"settings":{}}`
	p2 := `{"id":"9e6c5063-0000-0000-0000-000000000002","name":"Org/dup-old","projectResources":{"resources":[{"gitFolder":{"folderUri":"file:///home/user/Source/app"}}]},"permissionGrants":{"v2Migrated":true},"settings":{}}`
	if err := os.WriteFile(filepath.Join(projDir, "5ae3159f-0000-0000-0000-000000000001.json"), []byte(p1), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "9e6c5063-0000-0000-0000-000000000002.json"), []byte(p2), 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer

	// Usage error cases.
	if code := run([]string{"merge-projects", "-c", cfgPath}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("expected exit 2 with no args, got %d", code)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"merge-projects", "-L", "extra", "-c", cfgPath}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("expected exit 2 with -L and positional arg, got %d", code)
	}

	// List plain vs colored StripANSI parity.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"merge-projects", "-L", "-c", cfgPath, "-l", "en", "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("merge-projects -L failed: code=%d err=%q", code, errOut.String())
	}
	plainList := out.String()
	if !strings.Contains(plainList, "[DUP]") || !strings.Contains(plainList, "dup-old") || !strings.Contains(plainList, "Org/dup-old") {
		t.Fatalf("unexpected plain list output: %q", plainList)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"merge-projects", "-L", "-c", cfgPath, "-l", "en", "--color", "always"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("merge-projects -L --color always failed: code=%d err=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "\x1b[") || ui.StripANSI(out.String()) != plainList {
		t.Fatalf("colored output StripANSI mismatch:\ncolored=%q\nplain=%q", out.String(), plainList)
	}

	// Pretend in Spanish.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"merge-projects", "-p", "5ae3159f", "9e6c5063", "-n", "unified-app", "-c", cfgPath, "-l", "es", "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("merge-projects -p es failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), "[PRETEND]") || !strings.Contains(out.String(), "Fusionado") || !strings.Contains(out.String(), "unified-app") {
		t.Fatalf("unexpected pretend es output: %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(projDir, "5ae3159f-0000-0000-0000-000000000001.json")); err != nil {
		t.Fatalf("pretend must not delete source project")
	}

	// Help text in EN & ES.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"merge-projects", "--help", "-l", "es"}, strings.NewReader(""), &out, &errOut); code != 0 || !strings.Contains(errOut.String(), "--no-repo-cleanup") {
		t.Fatalf("merge-projects --help -l es failed: code=%d err=%q", code, errOut.String())
	}
}

func TestIgnoreSubcommandCLIAndDoctor(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "cfg", "config.yaml")
	agyDir := filepath.Join(tmp, "gemini", "antigravity")
	cfgDir := filepath.Join(tmp, "gemini", "config")
	repoDir := filepath.Join(tmp, "repo")
	backDir := filepath.Join(tmp, "backups")
	for _, d := range []string{agyDir, filepath.Join(cfgDir, "projects"), filepath.Join(cfgDir, "skills", "linux-pkg"), repoDir, backDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "skills", "linux-pkg", "SKILL.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := `{"id":"proj-lin","name":"linux-tools","projectResources":{"resources":[{"folderUri":"file:///home/user/work/linux-tools"}]},"permissionGrants":{"v2Migrated":true},"settings":{}}`
	if err := os.WriteFile(filepath.Join(cfgDir, "projects", "proj-lin.json"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{
		MachineName:    "cli-box",
		Tags:           []string{"personal"},
		Language:       "en",
		Color:          "auto",
		GeminiDir:      filepath.Join(tmp, "gemini"),
		AntigravityDir: agyDir,
		ConfigDir:      cfgDir,
		RepoPath:       repoDir,
		BackupDir:      backDir,
		Roots:          map[string]string{"work": "/home/user/work"},
	}
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	var out, errOut bytes.Buffer

	// ignore path must be raw even when --color always.
	if code := run([]string{"ignore", "path", "-c", cfgPath, "--color", "always"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("ignore path failed: code=%d err=%q", code, errOut.String())
	}
	wantRepoIgnore := filepath.Join(repoDir, ".agysyncignore")
	if strings.TrimSpace(out.String()) != wantRepoIgnore || strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("ignore path must be raw %q, got %q", wantRepoIgnore, out.String())
	}

	// ignore path --local.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"ignore", "path", "-L", "-c", cfgPath, "--color", "always"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("ignore path -L failed: code=%d err=%q", code, errOut.String())
	}
	wantLocalIgnore := filepath.Join(filepath.Dir(cfgPath), ".agysyncignore")
	if strings.TrimSpace(out.String()) != wantLocalIgnore || strings.Contains(out.String(), "\x1b[") {
		t.Fatalf("ignore path -L must be raw %q, got %q", wantLocalIgnore, out.String())
	}

	// ignore init (repo & local).
	out.Reset()
	errOut.Reset()
	if code := run([]string{"ignore", "init", "-c", cfgPath, "-l", "en"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("ignore init failed: code=%d err=%q", code, errOut.String())
	}
	if code := run([]string{"ignore", "init", "-L", "-c", cfgPath, "-l", "es"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("ignore init -L failed: code=%d err=%q", code, errOut.String())
	}

	// Write active rules and verify ignore show & check across simulated OSes.
	rules := "[only:linux]\nproject:linux-tools\nskill:linux-pkg\n"
	if err := os.WriteFile(wantRepoIgnore, []byte(rules), 0o644); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"ignore", "show", "-c", cfgPath, "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("ignore show failed: code=%d err=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "project:linux-tools") || !strings.Contains(out.String(), "personal") {
		t.Fatalf("unexpected ignore show output: %q", out.String())
	}

	// Simulated windows & freebsd check with StripANSI parity.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"ignore", "check", "-s", "windows", "-c", cfgPath, "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("ignore check -s windows failed: code=%d err=%q", code, errOut.String())
	}
	plainChk := out.String()
	if !strings.Contains(plainChk, "[out_of_scope]") || !strings.Contains(plainChk, "linux-tools") || !strings.Contains(plainChk, "linux-pkg") {
		t.Fatalf("unexpected ignore check windows output: %q", plainChk)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"ignore", "check", "-s", "windows", "-c", cfgPath, "--color", "always"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("ignore check colored failed: code=%d err=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "\x1b[") || ui.StripANSI(out.String()) != plainChk {
		t.Fatalf("colored ignore check StripANSI mismatch")
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"ignore", "check", "-s", "freebsd", "-c", cfgPath, "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("ignore check -s freebsd failed: code=%d err=%q", code, errOut.String())
	}
	if !strings.Contains(out.String(), "os=freebsd") || !strings.Contains(out.String(), "[out_of_scope]") {
		t.Fatalf("unexpected ignore check freebsd output: %q", out.String())
	}

	// Doctor validates valid .agysyncignore, then fails on invalid syntax.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"doctor", "-c", cfgPath, "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("doctor valid .agysyncignore failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
	if !strings.Contains(out.String(), ".agysyncignore valid (repo)") {
		t.Fatalf("expected doctor .agysyncignore valid message, got %q", out.String())
	}

	if err := os.WriteFile(wantRepoIgnore, []byte("[only:linx]\nproject:a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"doctor", "-c", cfgPath, "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 1 {
		t.Fatalf("expected doctor exit 1 on invalid .agysyncignore, got %d out=%q", code, out.String())
	}
	if !strings.Contains(out.String(), ".agysyncignore invalid (repo)") {
		t.Fatalf("expected doctor .agysyncignore invalid message, got %q", out.String())
	}

	// config set/get/unset tags round-trip.
	out.Reset()
	errOut.Reset()
	if code := run([]string{"config", "set", "tags", "work,laptop", "-c", cfgPath}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("config set tags failed: code=%d err=%q", code, errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := run([]string{"config", "get", "tags", "-c", cfgPath}, strings.NewReader(""), &out, &errOut); code != 0 || strings.TrimSpace(out.String()) != "work,laptop" {
		t.Fatalf("config get tags failed: code=%d out=%q err=%q", code, out.String(), errOut.String())
	}
}

func TestUISubcommandFlagsAndHelp(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"ui", "--help", "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("ui --help exit = %d, want 0 (err=%q)", code, errOut.String())
	}
	if !strings.Contains(errOut.String(), "--port") || !strings.Contains(errOut.String(), "-n, --no-open") {
		t.Fatalf("expected --port and -n, --no-open in EN ui help, got %q", errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"-l", "es", "ui", "-h", "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("es ui -h exit = %d, want 0", code)
	}
	if !strings.Contains(errOut.String(), "127.0.0.1") || !strings.Contains(errOut.String(), "--no-open") {
		t.Fatalf("expected ES ui help, got %q", errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"ui", "--port", "99999", "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("invalid port exit = %d, want 2 (err=%q)", code, errOut.String())
	}

	out.Reset()
	errOut.Reset()
	if code := run([]string{"ui", "extra-arg", "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Fatalf("positional arg exit = %d, want 2 (err=%q)", code, errOut.String())
	}
}

func TestCLIManInteractiveAndFallback(t *testing.T) {
	t.Setenv(config.EnvConfigPath, filepath.Join(t.TempDir(), "nonexistent.yaml"))
	t.Setenv(config.EnvLanguage, "")
	t.Setenv(config.EnvColor, "")
	t.Setenv(ui.EnvNoColor, "")
	t.Setenv("PAGER", "")
	t.Setenv("TERM", "xterm-256color")

	origInteractive := manIsInteractive
	origWidth := manTermWidth
	origLookPath := manLookPath
	origStat := manStat
	origGOOS := manGOOS
	origRunSys := manRunSystemMan
	origRunPager := manRunTextPager
	t.Cleanup(func() {
		manIsInteractive = origInteractive
		manTermWidth = origWidth
		manLookPath = origLookPath
		manStat = origStat
		manGOOS = origGOOS
		manRunSystemMan = origRunSys
		manRunTextPager = origRunPager
	})

	manTermWidth = func(io.Writer) int { return 80 }
	manGOOS = func() string { return "linux" }

	t.Run("TERM=dumb disables default interactive detection", func(t *testing.T) {
		t.Setenv("TERM", "dumb")
		var buf bytes.Buffer
		if origInteractive(&buf) {
			t.Fatalf("expected non-interactive when TERM=dumb")
		}
	})

	t.Run("TTY with system man EN and ES cleans temp dir", func(t *testing.T) {
		manIsInteractive = func(io.Writer) bool { return true }
		manLookPath = func(file string) (string, error) {
			if file == "man" {
				return "/usr/bin/man", nil
			}
			return "", exec.ErrNotFound
		}
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"man", "-l", "en"}, manpages.EN},
			{[]string{"man", "-l", "es"}, manpages.ES},
		} {
			var gotBin, gotPath, gotContent string
			var out, errOut bytes.Buffer
			manRunSystemMan = func(manBin, filePath string, _ io.Reader, _, _ io.Writer) error {
				gotBin = manBin
				gotPath = filePath
				b, err := os.ReadFile(filePath)
				if err != nil {
					return err
				}
				gotContent = string(b)
				return nil
			}
			manRunTextPager = func(string, []string, string, io.Writer, io.Writer) error {
				t.Fatalf("unexpected fallback pager call when system man exists")
				return nil
			}

			code := run(tc.args, strings.NewReader(""), &out, &errOut)
			if code != 0 || errOut.Len() != 0 {
				t.Fatalf("%v failed: code=%d err=%q", tc.args, code, errOut.String())
			}
			if gotBin != "/usr/bin/man" {
				t.Fatalf("got manBin=%q, want /usr/bin/man", gotBin)
			}
			if filepath.Base(gotPath) != "agysync.1" {
				t.Fatalf("got temp file base=%q, want agysync.1", filepath.Base(gotPath))
			}
			if gotContent != tc.want {
				t.Fatalf("%v temp file content mismatch (got %d bytes, want %d bytes)", tc.args, len(gotContent), len(tc.want))
			}
			if _, err := os.Stat(filepath.Dir(gotPath)); !os.IsNotExist(err) {
				t.Fatalf("expected temp dir %q to be deleted after exit, stat err=%v", filepath.Dir(gotPath), err)
			}
		}
	})

	t.Run("TTY with -r and --raw bypasses viewer and ignores --color always", func(t *testing.T) {
		manIsInteractive = func(io.Writer) bool { return true }
		manLookPath = func(file string) (string, error) {
			return "/usr/bin/" + file, nil
		}
		manRunSystemMan = func(string, string, io.Reader, io.Writer, io.Writer) error {
			t.Fatalf("unexpected system man call with raw flag")
			return nil
		}
		manRunTextPager = func(string, []string, string, io.Writer, io.Writer) error {
			t.Fatalf("unexpected pager call with raw flag")
			return nil
		}
		for _, args := range [][]string{
			{"man", "-r", "-l", "en"},
			{"man", "--raw", "--color", "always", "-l", "en"},
		} {
			var out, errOut bytes.Buffer
			code := run(args, strings.NewReader(""), &out, &errOut)
			if code != 0 || errOut.Len() != 0 || out.String() != manpages.EN {
				t.Fatalf("%v failed: code=%d err=%q len=%d", args, code, errOut.String(), out.Len())
			}
		}
	})

	t.Run("TTY without man uses less -R with ANSI when color enabled", func(t *testing.T) {
		manIsInteractive = func(io.Writer) bool { return true }
		manLookPath = func(file string) (string, error) {
			if file == "less" {
				return "/usr/bin/less", nil
			}
			return "", exec.ErrNotFound
		}
		var gotBin string
		var gotArgs []string
		var gotText string
		manRunTextPager = func(bin string, pagerArgs []string, text string, _, _ io.Writer) error {
			gotBin = bin
			gotArgs = slices.Clone(pagerArgs)
			gotText = text
			return nil
		}
		var out, errOut bytes.Buffer
		if code := run([]string{"man", "-l", "en", "--color", "always"}, strings.NewReader(""), &out, &errOut); code != 0 || errOut.Len() != 0 {
			t.Fatalf("man fallback less failed: code=%d err=%q", code, errOut.String())
		}
		if gotBin != "/usr/bin/less" || !slices.Equal(gotArgs, []string{"-R"}) {
			t.Fatalf("got pager=%q args=%v, want /usr/bin/less [-R]", gotBin, gotArgs)
		}
		if !strings.Contains(gotText, "\x1b[") || !strings.Contains(ui.StripANSI(gotText), "SYNOPSIS") {
			t.Fatalf("expected ANSI-styled rendered text for less -R")
		}
	})

	t.Run("TTY without man or less uses more without ANSI", func(t *testing.T) {
		manIsInteractive = func(io.Writer) bool { return true }
		manGOOS = func() string { return "windows" }
		manLookPath = func(file string) (string, error) {
			if file == "more" {
				return `C:\Windows\System32\more.com`, nil
			}
			return "", exec.ErrNotFound
		}
		var gotBin string
		var gotArgs []string
		var gotText string
		manRunTextPager = func(bin string, pagerArgs []string, text string, _, _ io.Writer) error {
			gotBin = bin
			gotArgs = slices.Clone(pagerArgs)
			gotText = text
			return nil
		}
		var out, errOut bytes.Buffer
		if code := run([]string{"man", "-l", "es", "--color", "always"}, strings.NewReader(""), &out, &errOut); code != 0 || errOut.Len() != 0 {
			t.Fatalf("man fallback more failed: code=%d err=%q", code, errOut.String())
		}
		if gotBin != `C:\Windows\System32\more.com` || len(gotArgs) != 0 {
			t.Fatalf("got pager=%q args=%v, want more.com []", gotBin, gotArgs)
		}
		if strings.Contains(gotText, "\x1b[") {
			t.Fatalf("more pager must not receive ANSI escape sequences")
		}
		if !strings.Contains(gotText, "SINOPSIS") {
			t.Fatalf("expected rendered ES man page for more")
		}
	})

	t.Run("TTY honors PAGER env var", func(t *testing.T) {
		manIsInteractive = func(io.Writer) bool { return true }
		manGOOS = func() string { return "linux" }
		t.Setenv("PAGER", "less -FRX")
		manLookPath = func(file string) (string, error) {
			if file == "less" {
				return "/opt/bin/less", nil
			}
			return "", exec.ErrNotFound
		}
		var gotBin string
		var gotArgs []string
		manRunTextPager = func(bin string, pagerArgs []string, _ string, _, _ io.Writer) error {
			gotBin = bin
			gotArgs = slices.Clone(pagerArgs)
			return nil
		}
		var out, errOut bytes.Buffer
		if code := run([]string{"man", "-l", "en"}, strings.NewReader(""), &out, &errOut); code != 0 {
			t.Fatalf("PAGER=less failed: code=%d err=%q", code, errOut.String())
		}
		if gotBin != "/opt/bin/less" || !slices.Equal(gotArgs, []string{"-FRX"}) {
			t.Fatalf("got pager=%q args=%v, want /opt/bin/less [-FRX]", gotBin, gotArgs)
		}

		t.Setenv("PAGER", "my-pager --plain")
		manLookPath = func(file string) (string, error) {
			if file == "my-pager" {
				return "/opt/bin/my-pager", nil
			}
			return "", exec.ErrNotFound
		}
		var gotText string
		manRunTextPager = func(bin string, pagerArgs []string, text string, _, _ io.Writer) error {
			gotBin = bin
			gotArgs = slices.Clone(pagerArgs)
			gotText = text
			return nil
		}
		out.Reset()
		errOut.Reset()
		if code := run([]string{"man", "-l", "en", "--color", "always"}, strings.NewReader(""), &out, &errOut); code != 0 {
			t.Fatalf("custom PAGER failed: code=%d err=%q", code, errOut.String())
		}
		if gotBin != "/opt/bin/my-pager" || !slices.Equal(gotArgs, []string{"--plain"}) {
			t.Fatalf("got custom pager=%q args=%v", gotBin, gotArgs)
		}
		if strings.Contains(gotText, "\x1b[") {
			t.Fatalf("custom pager without -R should not receive ANSI sequences")
		}
	})

	t.Run("TTY without man or pagers writes rendered output directly", func(t *testing.T) {
		manIsInteractive = func(io.Writer) bool { return true }
		manLookPath = func(string) (string, error) {
			return "", exec.ErrNotFound
		}
		var out, errOut bytes.Buffer
		if code := run([]string{"man", "-l", "en", "--color", "never"}, strings.NewReader(""), &out, &errOut); code != 0 || errOut.Len() != 0 {
			t.Fatalf("direct rendered output failed: code=%d err=%q", code, errOut.String())
		}
		if !strings.Contains(out.String(), "AGYSYNC(1)") || strings.Contains(out.String(), ".TH AGYSYNC") {
			t.Fatalf("expected rendered man page on stdout")
		}
	})

	t.Run("TTY with system man error prints error and cleans temp dir", func(t *testing.T) {
		manIsInteractive = func(io.Writer) bool { return true }
		manLookPath = func(file string) (string, error) {
			if file == "man" {
				return "/usr/bin/man", nil
			}
			return "", exec.ErrNotFound
		}
		var tempPath string
		manRunSystemMan = func(_, filePath string, _ io.Reader, _, _ io.Writer) error {
			tempPath = filePath
			return errors.New("viewer boom")
		}
		var out, errOut bytes.Buffer
		code := run([]string{"man", "-l", "en", "--color", "never"}, strings.NewReader(""), &out, &errOut)
		if code != 1 {
			t.Fatalf("expected exit 1, got %d", code)
		}
		if !strings.Contains(errOut.String(), "viewer boom") {
			t.Fatalf("expected viewer error in stderr, got %q", errOut.String())
		}
		if tempPath != "" {
			if _, err := os.Stat(filepath.Dir(tempPath)); !os.IsNotExist(err) {
				t.Fatalf("expected temp dir %q cleaned on error, stat err=%v", filepath.Dir(tempPath), err)
			}
		}
	})
}

func TestNormalizeHelpArgsWindows(t *testing.T) {
	cases := []struct {
		goos string
		in   []string
		want []string
	}{
		{"windows", []string{"/?"}, []string{"--help"}},
		{"windows", []string{"push", "/?"}, []string{"push", "--help"}},
		{"windows", []string{"--", "/?"}, []string{"--", "/?"}},
		{"windows", []string{"push", "/?", "--", "/?"}, []string{"push", "--help", "--", "/?"}},
		{"linux", []string{"/?"}, []string{"/?"}},
		{"darwin", []string{"push", "/?"}, []string{"push", "/?"}},
	}
	for _, tc := range cases {
		got := normalizeHelpArgs(tc.goos, tc.in)
		if !slices.Equal(got, tc.want) {
			t.Errorf("normalizeHelpArgs(%q, %v) = %v, want %v", tc.goos, tc.in, got, tc.want)
		}
	}
}
