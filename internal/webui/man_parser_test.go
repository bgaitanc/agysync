package webui

import (
	"slices"
	"strings"
	"testing"

	manpages "github.com/bgaitanc/agysync/docs/man"
)

func TestParseManDocumentENAndES(t *testing.T) {
	forbidden := []string{".PP", ".TP", ".SH", ".SS", ".EX", ".EE", `\fB`, `\fI`, `\fR`, `\fP`, `\-`, `\e`}

	cases := []struct {
		locale   string
		src      string
		headings []string
	}{
		{
			locale:   "en",
			src:      manpages.EN,
			headings: []string{"NAME", "COMMANDS", "CONFIGURATION"},
		},
		{
			locale:   "es",
			src:      manpages.ES,
			headings: []string{"NOMBRE", "COMANDOS", "CONFIGURACIÓN"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.locale, func(t *testing.T) {
			doc := parseManDocument(tc.locale, tc.src)
			if doc.Locale != tc.locale {
				t.Fatalf("locale = %q, want %q", doc.Locale, tc.locale)
			}
			if doc.Title != "AGYSYNC" {
				t.Fatalf("title = %q, want AGYSYNC", doc.Title)
			}
			if doc.Section != "1" {
				t.Fatalf("section = %q, want 1", doc.Section)
			}
			if len(doc.Sections) < 8 {
				t.Fatalf("expected at least 8 sections, got %d", len(doc.Sections))
			}

			seenIDs := map[string]bool{}
			var gotHeadings []string
			for _, sec := range doc.Sections {
				if sec.ID == "" {
					t.Fatalf("section %q has empty ID", sec.Heading)
				}
				if seenIDs[sec.ID] {
					t.Fatalf("duplicate section ID %q", sec.ID)
				}
				seenIDs[sec.ID] = true
				gotHeadings = append(gotHeadings, sec.Heading)

				for _, blk := range sec.Blocks {
					checkText := func(label, s string) {
						for _, bad := range forbidden {
							if strings.Contains(s, bad) {
								t.Fatalf("leaked roff token %q in %s (%s): %q", bad, sec.Heading, label, s)
							}
						}
					}
					checkText("heading", blk.Heading)
					for _, sp := range blk.Term {
						checkText("term", sp.Text)
					}
					for _, sp := range blk.Spans {
						checkText("span", sp.Text)
					}
					for _, ln := range blk.Lines {
						checkText("code", ln)
					}
				}
			}

			for _, want := range tc.headings {
				if !slices.Contains(gotHeadings, want) {
					t.Fatalf("missing heading %q in %v", want, gotHeadings)
				}
			}
		})
	}
}
