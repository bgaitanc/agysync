package main

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	manpages "github.com/bgaitanc/agysync/docs/man"
	"github.com/bgaitanc/agysync/internal/ui"
)

var (
	rawRoffDirectiveRe = regexp.MustCompile(`(?m)^\.(TH|SH|SS|PP|TP|EX|EE|BR|BI|RB|RI|B|I|br)(\s|$)`)
	rawRoffEscapeRe    = regexp.MustCompile(`\\f[BIRP]|\\-|\\e`)
)

func TestRenderRoffCleanAndANSIParity(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		headings []string
	}{
		{
			name:     "EN",
			src:      manpages.EN,
			headings: []string{"AGYSYNC(1)", "NAME", "SYNOPSIS", "OPTIONS", "EXAMPLES"},
		},
		{
			name:     "ES",
			src:      manpages.ES,
			headings: []string{"AGYSYNC(1)", "NOMBRE", "SINOPSIS", "OPCIONES", "EJEMPLOS"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plain := renderRoff(tc.src, 80, ui.New(false))
			colored := renderRoff(tc.src, 80, ui.New(true))

			if strings.Contains(plain, "\x1b[") {
				t.Fatalf("plain output must not contain ANSI escapes")
			}
			if !strings.Contains(colored, "\x1b[") {
				t.Fatalf("colored output expected ANSI escapes")
			}
			if stripped := ui.StripANSI(colored); stripped != plain {
				t.Fatalf("ui.StripANSI(colored) != plain:\nfirst diff check failed (plain=%d bytes, stripped=%d bytes)", len(plain), len(stripped))
			}

			if m := rawRoffDirectiveRe.FindString(plain); m != "" {
				t.Fatalf("rendered output leaked raw roff directive %q", m)
			}
			if m := rawRoffEscapeRe.FindString(plain); m != "" {
				t.Fatalf("rendered output leaked raw roff escape %q", m)
			}

			for _, h := range tc.headings {
				if !strings.Contains(plain, h) {
					t.Errorf("rendered output missing expected heading %q", h)
				}
			}
			if !strings.HasSuffix(plain, "\n") {
				t.Errorf("rendered output should end with trailing newline")
			}
		})
	}
}

func TestRenderRoffWordWrapAndVerbatimExamples(t *testing.T) {
	longLine := "agysync-example-command --with-a-very-long-argument-that-exceeds-sixty-columns-easily"
	src := strings.Join([]string{
		`.TH TEST 1 "2026-01-01" "test" "User Commands"`,
		`.SH DESCRIPTION`,
		`This is a deliberately long paragraph that should wrap cleanly before sixty columns when formatted by the built\-in renderer.`,
		`.EX`,
		longLine,
		`.EE`,
	}, "\n")

	out := renderRoff(src, 60, ui.New(false))
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")

	foundVerbatim := false
	for _, line := range lines {
		if strings.Contains(line, longLine) {
			foundVerbatim = true
			continue
		}
		if w := utf8.RuneCountInString(line); w > 60 {
			t.Errorf("non-example line exceeds 60 columns (%d): %q", w, line)
		}
	}
	if !foundVerbatim {
		t.Fatalf("expected verbatim .EX line in output:\n%s", out)
	}
}
