package ui

import (
	"bytes"
	"strings"
	"testing"
)

func TestNormalizeAndResolveMode(t *testing.T) {
	normCases := []struct {
		in   string
		want Mode
		ok   bool
	}{
		{"auto", ModeAuto, true},
		{"AUTO", ModeAuto, true},
		{"always", ModeAlways, true},
		{"y", ModeAlways, true},
		{"YES", ModeAlways, true},
		{"true", ModeAlways, true},
		{"1", ModeAlways, true},
		{"never", ModeNever, true},
		{"n", ModeNever, true},
		{"NO", ModeNever, true},
		{"false", ModeNever, true},
		{"0", ModeNever, true},
		{"", "", false},
		{"purple", "", false},
	}
	for _, tc := range normCases {
		got, ok := NormalizeMode(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("NormalizeMode(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	// Precedence: flag > env > cfg > auto
	if got, err := ResolveMode("n", "always", "always"); err != nil || got != ModeNever {
		t.Fatalf("ResolveMode flag override = (%q, %v), want never", got, err)
	}
	if got, err := ResolveMode("", "y", "never"); err != nil || got != ModeAlways {
		t.Fatalf("ResolveMode env override = (%q, %v), want always", got, err)
	}
	if got, err := ResolveMode("", "", "never"); err != nil || got != ModeNever {
		t.Fatalf("ResolveMode cfg fallback = (%q, %v), want never", got, err)
	}
	if got, err := ResolveMode("", "bogus", "always"); err != nil || got != ModeAlways {
		t.Fatalf("ResolveMode invalid env fallback = (%q, %v), want always", got, err)
	}
	if got, err := ResolveMode("", "", ""); err != nil || got != ModeAuto {
		t.Fatalf("ResolveMode default = (%q, %v), want auto", got, err)
	}
	if _, err := ResolveMode("purple", "", ""); err == nil {
		t.Fatalf("expected error for invalid flag mode")
	}
}

func TestShouldColorAndEnvironment(t *testing.T) {
	t.Setenv(EnvNoColor, "")
	t.Setenv("TERM", "xterm-256color")

	var buf bytes.Buffer
	if ShouldColor(ModeAuto, &buf) {
		t.Fatalf("expected auto mode on bytes.Buffer to return false")
	}
	if ShouldColor(ModeNever, &buf) {
		t.Fatalf("expected never mode to return false")
	}
	if !ShouldColor(ModeAlways, &buf) {
		t.Fatalf("expected always mode to return true even on bytes.Buffer")
	}

	// NO_COLOR disables auto even if writer were a TTY, and never affects ModeAlways.
	t.Setenv(EnvNoColor, "1")
	if ShouldColor(ModeAuto, &buf) {
		t.Fatalf("expected NO_COLOR=1 to keep auto mode false")
	}
	if !ShouldColor(ModeAlways, &buf) {
		t.Fatalf("expected always mode to override NO_COLOR")
	}

	t.Setenv(EnvNoColor, "")
	t.Setenv("TERM", "dumb")
	if ShouldColor(ModeAuto, &buf) {
		t.Fatalf("expected TERM=dumb to disable auto color")
	}
}

func TestStyleHelpersAndRoundTrip(t *testing.T) {
	off := New(false)
	on := New(true)

	if off.Enabled() {
		t.Fatalf("expected off.Enabled() == false")
	}
	if !on.Enabled() {
		t.Fatalf("expected on.Enabled() == true")
	}

	checks := []struct {
		name string
		got  func(*Style) string
		want string
	}{
		{"Bold", func(s *Style) string { return s.Bold("hi") }, "hi"},
		{"Dim", func(s *Style) string { return s.Dim("hi") }, "hi"},
		{"Red", func(s *Style) string { return s.Red("hi") }, "hi"},
		{"Green", func(s *Style) string { return s.Green("hi") }, "hi"},
		{"Yellow", func(s *Style) string { return s.Yellow("hi") }, "hi"},
		{"Blue", func(s *Style) string { return s.Blue("hi") }, "hi"},
		{"Magenta", func(s *Style) string { return s.Magenta("hi") }, "hi"},
		{"Cyan", func(s *Style) string { return s.Cyan("hi") }, "hi"},
		{"BoldGreen", func(s *Style) string { return s.BoldGreen("hi") }, "hi"},
		{"BoolTrue", func(s *Style) string { return s.Bool(true) }, "true"},
		{"BoolFalse", func(s *Style) string { return s.Bool(false) }, "false"},
		{"PretendTag", func(s *Style) string { return s.PretendTag() }, "[PRETEND]"},
		{"Badge", func(s *Style) string { return s.Badge("[OK]     ", s.BoldGreen) }, "[OK]     "},
		{"ActionImport", func(s *Style) string { return s.ActionTag("import") }, "[import]"},
		{"ActionUpdate", func(s *Style) string { return s.ActionTag("update") }, "[update]"},
		{"ActionPrune", func(s *Style) string { return s.ActionTag("prune") }, "[prune]"},
		{"ActionSkip", func(s *Style) string { return s.ActionTag("skip_local_newer") }, "[skip_local_newer]"},
		{"CustAction", func(s *Style) string { return s.CustActionTag("skill", "import") }, "[skill:import]"},
		{"LabelLine", func(s *Style) string { return s.LabelLine("  Machine: box") }, "  Machine: box"},
		{"StatusLine", func(s *Style) string { return s.StatusLine("Machine: box", s.Bold) }, "Machine: box"},
		{"ErrorLine", func(s *Style) string { return s.ErrorLine("Error: boom") }, "Error: boom"},
		{"WarnLineTag", func(s *Style) string { return s.WarnLine("[WARN] watch out") }, "[WARN] watch out"},
		{"WarnLinePlain", func(s *Style) string { return s.WarnLine("watch out") }, "watch out"},
		{"PromptDefault", func(s *Style) string { return s.Prompt("Machine [box]") }, "Machine [box]"},
		{"PromptYN", func(s *Style) string { return s.Prompt("Overwrite? (y/N)") }, "Overwrite? (y/N)"},
	}

	for _, tc := range checks {
		plain := tc.got(off)
		if plain != tc.want {
			t.Errorf("%s disabled = %q, want %q", tc.name, plain, tc.want)
		}
		styled := tc.got(on)
		if !strings.Contains(styled, "\x1b[") {
			t.Errorf("%s enabled = %q, expected ANSI escape sequence", tc.name, styled)
		}
		if stripped := StripANSI(styled); stripped != tc.want {
			t.Errorf("%s StripANSI(%q) = %q, want %q", tc.name, styled, stripped, tc.want)
		}
	}

	sampleUsage := `agysync — Cross-OS backup and sync

Usage:
  agysync [-c|--config <path>] <command> [options]

Commands:
  init            Create local config.yaml
  config          Inspect or update settings

Global options:
  -c, --config <path>          Path to config.yaml
      --color <mode>           Color mode

Supported keys:
  machine_name, language (en|es|auto), color (auto|always|never)

Run "agysync <command> --help" for details.
`
	if gotOff := off.FormatUsage(sampleUsage); gotOff != sampleUsage {
		t.Fatalf("FormatUsage disabled modified text")
	}
	gotOn := on.FormatUsage(sampleUsage)
	if !strings.Contains(gotOn, "\x1b[") {
		t.Fatalf("FormatUsage enabled produced no ANSI escapes")
	}
	if stripped := StripANSI(gotOn); stripped != sampleUsage {
		t.Fatalf("FormatUsage StripANSI mismatch:\ngot:\n%s\nwant:\n%s", stripped, sampleUsage)
	}
}

func TestWrapWarnWriter(t *testing.T) {
	var buf bytes.Buffer
	on := New(true)
	w := on.WrapWarnWriter(&buf)

	_, _ = w.Write([]byte("[warn] skipped oversized file: foo\n"))
	_, _ = w.Write([]byte("[aviso] archivo omitido: bar\n"))
	_, _ = w.Write([]byte("normal output line\n"))

	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d (%q)", len(lines), buf.String())
	}
	if !strings.Contains(lines[0], "\x1b[") || StripANSI(lines[0]) != "[warn] skipped oversized file: foo" {
		t.Fatalf("unexpected first line: %q", lines[0])
	}
	if !strings.Contains(lines[1], "\x1b[") || StripANSI(lines[1]) != "[aviso] archivo omitido: bar" {
		t.Fatalf("unexpected second line: %q", lines[1])
	}
	if lines[2] != "normal output line" {
		t.Fatalf("expected non-warning line untouched, got %q", lines[2])
	}
}
