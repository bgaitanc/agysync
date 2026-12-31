package ignore

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAndStrictErrors(t *testing.T) {
	t.Run("valid multi-section CRLF", func(t *testing.T) {
		src := "# comment\r\n" +
			"project:scratch-*\r\n" +
			"[only:linux,bsd]\r\n" +
			"project:unix-tools\r\n" +
			"[only:linux+tag:work]\r\n" +
			"file:mcp_config.json # inline comment\r\n" +
			"[exclude:windows+!machine:dev-*]\r\n" +
			"skill:posix-*\r\n" +
			"!skill:posix-shared\r\n"

		rules, err := Parse("test.agysyncignore", false, src)
		if err != nil {
			t.Fatalf("unexpected parse error: %v", err)
		}
		if len(rules) != 5 {
			t.Fatalf("got %d rules, want 5", len(rules))
		}
		if rules[0].Section != SectionIgnore || rules[0].Kind != KindProject || rules[0].Pattern != "scratch-*" {
			t.Fatalf("rule 0 mismatch: %+v", rules[0])
		}
		if rules[4].Negated != true || rules[4].Kind != KindSkill || rules[4].Pattern != "posix-shared" {
			t.Fatalf("rule 4 mismatch: %+v", rules[4])
		}
	})

	cases := []struct {
		name    string
		content string
		wantSub string
	}{
		{"unknown OS", "[only:linx]\nproject:a\n", "unknown environment selector"},
		{"unknown section", "[linux]\nproject:a\n", "unknown section header"},
		{"unclosed section", "[only:linux\nproject:a\n", "unclosed section"},
		{"empty expr", "[only:]\nproject:a\n", "empty environment expression"},
		{"empty OR branch", "[only:linux,]\nproject:a\n", "empty OR branch"},
		{"empty AND term", "[only:linux+]\nproject:a\n", "empty AND term"},
		{"invalid tag", "[only:tag:bad tag]\nproject:a\n", "invalid tag selector"},
		{"missing prefix", "scratch-*\n", "missing entity prefix"},
		{"unknown prefix", "foo:bar\n", "unknown entity prefix"},
		{"empty pattern", "project:   \n", "empty pattern"},
		{"empty negated rule", "!\n", "empty negated rule"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse("rules.ignore", false, tc.content)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !strings.Contains(err.Error(), tc.wantSub) {
				t.Fatalf("error %q does not contain %q", err.Error(), tc.wantSub)
			}
			if !strings.Contains(err.Error(), "rules.ignore:1:") {
				t.Fatalf("error %q missing file:line prefix", err.Error())
			}
		})
	}
}

func TestEnvironmentExpressionsAndFamilies(t *testing.T) {
	rulesText := `
[only:linux]
project:linux-only

[only:macos]
project:mac-only

[only:windows]
project:win-only

[only:bsd]
project:bsd-only

[only:unix]
project:unix-only

[only:linux+tag:work]
project:work-linux

[exclude:windows]
project:no-win

[only:unix+!macos]
project:unix-no-mac

[only:machine:laptop-*]
skill:laptop-tool
`
	rules, err := Parse("repo/.agysyncignore", false, rulesText)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	tests := []struct {
		env      Env
		project  string
		wantAct  Action
	}{
		{NewEnv("linux", "box", []string{"work"}), "linux-only", ActionInclude},
		{NewEnv("windows", "box", nil), "linux-only", ActionOutOfScope},
		{NewEnv("darwin", "macbook", nil), "mac-only", ActionInclude},
		{NewEnv("linux", "box", nil), "mac-only", ActionOutOfScope},
		{NewEnv("windows", "pc", nil), "win-only", ActionInclude},
		{NewEnv("freebsd", "srv", nil), "bsd-only", ActionInclude},
		{NewEnv("openbsd", "srv", nil), "bsd-only", ActionInclude},
		{NewEnv("netbsd", "srv", nil), "bsd-only", ActionInclude},
		{NewEnv("dragonfly", "srv", nil), "bsd-only", ActionInclude},
		{NewEnv("linux", "box", nil), "bsd-only", ActionOutOfScope},
		{NewEnv("freebsd", "srv", nil), "unix-only", ActionInclude},
		{NewEnv("darwin", "mac", nil), "unix-only", ActionInclude},
		{NewEnv("windows", "pc", nil), "unix-only", ActionOutOfScope},
		{NewEnv("linux", "box", []string{"work"}), "work-linux", ActionInclude},
		{NewEnv("linux", "box", []string{"home"}), "work-linux", ActionOutOfScope},
		{NewEnv("windows", "pc", nil), "no-win", ActionOutOfScope},
		{NewEnv("linux", "box", nil), "no-win", ActionInclude},
		{NewEnv("freebsd", "srv", nil), "unix-no-mac", ActionInclude},
		{NewEnv("darwin", "mac", nil), "unix-no-mac", ActionOutOfScope},
	}

	for _, tc := range tests {
		m := &Matcher{Env: tc.env, Rules: rules}
		got := m.MatchProject(ProjectTarget{Name: tc.project})
		if got.Action != tc.wantAct {
			t.Errorf("env=%+v project=%q: got %s, want %s", tc.env, tc.project, got.Action, tc.wantAct)
		}
	}

	mLaptop := &Matcher{Env: NewEnv("linux", "laptop-1", nil), Rules: rules}
	if d := mLaptop.MatchSkill("laptop-tool"); d.Action != ActionInclude {
		t.Errorf("expected laptop-tool included on laptop-1, got %s", d.Action)
	}
	mDesk := &Matcher{Env: NewEnv("linux", "desktop-1", nil), Rules: rules}
	if d := mDesk.MatchSkill("laptop-tool"); d.Action != ActionOutOfScope {
		t.Errorf("expected laptop-tool out_of_scope on desktop-1, got %s", d.Action)
	}
}

func TestPrecedenceInheritanceAndLocalOverride(t *testing.T) {
	dir := t.TempDir()
	repoFile := filepath.Join(dir, "repo.ignore")
	localFile := filepath.Join(dir, "local.ignore")

	repoRules := `
[only:linux]
project:linux-app
!conv:aaaabbbb-1111
path:agysync://root/work/**
skill:linux-pkg
!file:skills/linux-pkg/README.md
`
	localRules := `
[ignore]
project:secret-local
[only:windows]
project:linux-app
`
	if err := os.WriteFile(repoFile, []byte(repoRules), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(localFile, []byte(localRules), 0o644); err != nil {
		t.Fatal(err)
	}

	mWin, err := LoadFiles(repoFile, localFile, NewEnv("windows", "win-pc", nil))
	if err != nil {
		t.Fatalf("LoadFiles: %v", err)
	}
	if !mWin.RepoExists || !mWin.LocalExists {
		t.Fatalf("expected both repo and local flags true")
	}

	// Local file overrides shared [only:linux] with [only:windows] for linux-app.
	if d := mWin.MatchProject(ProjectTarget{ID: "proj-1", Name: "linux-app"}); d.Action != ActionInclude {
		t.Fatalf("expected local override to include linux-app on windows, got %s", d.Action)
	}
	if d := mWin.MatchProject(ProjectTarget{ID: "proj-2", Name: "secret-local"}); d.Action != ActionIgnore {
		t.Fatalf("expected secret-local ignored, got %s", d.Action)
	}

	// Shared-only test: inheritance and !conv override.
	mSharedWin, err := LoadFiles(repoFile, "", NewEnv("windows", "win-pc", nil))
	if err != nil {
		t.Fatalf("LoadFiles shared: %v", err)
	}
	projIdx := NewProjectIndex([]ProjectTarget{
		{ID: "proj-1", Name: "linux-app", URIs: []string{"agysync://root/projects/linux-app"}},
	})

	inherited := mSharedWin.MatchConversation(ConvTarget{ID: "ccccdddd-2222", Title: "Setup", ProjectID: "proj-1"}, projIdx)
	if inherited.Action != ActionOutOfScope || !strings.HasPrefix(inherited.InheritedFrom, "project:linux-app") {
		t.Fatalf("expected inherited out_of_scope from linux-app, got %+v", inherited)
	}

	// Direct !conv rule overrides project inheritance.
	overridden := mSharedWin.MatchConversation(ConvTarget{ID: "aaaabbbb-1111-9999", Title: "Cross", ProjectID: "proj-1"}, projIdx)
	if overridden.Action != ActionInclude || overridden.InheritedFrom != "" {
		t.Fatalf("expected direct !conv override to include, got %+v", overridden)
	}

	// path: with ** glob.
	if d := mSharedWin.MatchConversation(ConvTarget{ID: "9999", URIs: []string{"agysync://root/work/sub/repo"}}, nil); d.Action != ActionOutOfScope {
		t.Fatalf("expected ** path rule to match, got %+v", d)
	}

	// Skill -> file inheritance and explicit file: override.
	if d := mSharedWin.MatchFile("skills/linux-pkg/SKILL.md"); d.Action != ActionOutOfScope || d.InheritedFrom != "skill:linux-pkg" {
		t.Fatalf("expected skill inheritance for SKILL.md, got %+v", d)
	}
	if d := mSharedWin.MatchFile("skills/linux-pkg/README.md"); d.Action != ActionInclude {
		t.Fatalf("expected explicit !file override for README.md, got %+v", d)
	}
}

func TestTemplatesParseCleanly(t *testing.T) {
	for _, loc := range []string{"en", "es"} {
		for _, isLocal := range []bool{false, true} {
			tmpl := Template(loc, isLocal)
			if _, err := Parse("template", isLocal, tmpl); err != nil {
				t.Fatalf("Template(%q, %v) failed to parse: %v", loc, isLocal, err)
			}
			low := strings.ToLower(tmpl)
			for _, forbidden := range []string{"brian", "gentoo", "linux_stuff", "bgaitanc/antigravity-sync-data"} {
				if strings.Contains(low, forbidden) {
					t.Fatalf("Template(%q, %v) contains forbidden string %q", loc, isLocal, forbidden)
				}
			}
		}
	}
}
