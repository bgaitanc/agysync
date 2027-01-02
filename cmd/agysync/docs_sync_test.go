package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	manpages "github.com/bgaitanc/agysync/docs/man"
)

type docStructure struct {
	headingLevels  []int
	tableRows      int
	fencedBlocks   int
	flags          []string
	shortLongFlags []string
	envVars        []string
	yamlKeys       []string
}

var (
	flagRe          = regexp.MustCompile(`--[a-z0-9-]+`)
	shortLongFlagRe = regexp.MustCompile("`(-[A-Za-z], --[a-z0-9-]+)")
	envVarRe        = regexp.MustCompile(`\bAGYSYNC_[A-Z0-9_]+\b`)
	yamlKeyRe       = regexp.MustCompile(`^\s*([a-z][a-z0-9_]*):`)
)

func parseDocStructure(content string) docStructure {
	var st docStructure
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	inFence := false
	fenceLang := ""
	yamlKeySet := map[string]bool{}
	flagSet := map[string]bool{}
	shortLongSet := map[string]bool{}
	envSet := map[string]bool{}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			if !inFence {
				inFence = true
				fenceLang = strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
				st.fencedBlocks++
			} else {
				inFence = false
				fenceLang = ""
			}
			continue
		}

		if !inFence {
			if strings.HasPrefix(trimmed, "#") {
				level := 0
				for level < len(trimmed) && trimmed[level] == '#' {
					level++
				}
				if level > 0 && level < len(trimmed) && trimmed[level] == ' ' {
					st.headingLevels = append(st.headingLevels, level)
				}
			}
			if strings.HasPrefix(trimmed, "|") && strings.HasSuffix(trimmed, "|") {
				st.tableRows++
			}
		} else if fenceLang == "yaml" {
			if m := yamlKeyRe.FindStringSubmatch(line); len(m) == 2 {
				yamlKeySet[m[1]] = true
			}
		}

		for _, f := range flagRe.FindAllString(line, -1) {
			flagSet[f] = true
		}
		for _, m := range shortLongFlagRe.FindAllStringSubmatch(line, -1) {
			if len(m) == 2 {
				shortLongSet[m[1]] = true
			}
		}
		for _, ev := range envVarRe.FindAllString(line, -1) {
			envSet[ev] = true
		}
	}

	for k := range flagSet {
		st.flags = append(st.flags, k)
	}
	for k := range shortLongSet {
		st.shortLongFlags = append(st.shortLongFlags, k)
	}
	for k := range envSet {
		st.envVars = append(st.envVars, k)
	}
	for k := range yamlKeySet {
		st.yamlKeys = append(st.yamlKeys, k)
	}
	sort.Strings(st.flags)
	sort.Strings(st.shortLongFlags)
	sort.Strings(st.envVars)
	sort.Strings(st.yamlKeys)
	return st
}

func TestBilingualDocumentationSync(t *testing.T) {
	enPath := filepath.Join("..", "..", "README.md")
	esPath := filepath.Join("..", "..", "README.es.md")

	enBytes, err := os.ReadFile(enPath)
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	esBytes, err := os.ReadFile(esPath)
	if err != nil {
		t.Fatalf("read README.es.md: %v", err)
	}

	enText := string(enBytes)
	esText := string(esBytes)

	// Cross-links must exist in both files.
	if !strings.Contains(enText, "(README.es.md)") {
		t.Errorf("README.md must link to README.es.md")
	}
	if !strings.Contains(esText, "(README.md)") {
		t.Errorf("README.es.md must link to README.md")
	}

	// Ensure neither README leaks personal/local installation details.
	forbidden := []string{"brian", "gentoo", "linux_stuff", "bgaitanc/antigravity-sync-data", "96068d70"}
	for _, needle := range forbidden {
		if strings.Contains(strings.ToLower(enText), needle) {
			t.Errorf("README.md contains personal/local reference %q", needle)
		}
		if strings.Contains(strings.ToLower(esText), needle) {
			t.Errorf("README.es.md contains personal/local reference %q", needle)
		}
	}

	enStruct := parseDocStructure(enText)
	esStruct := parseDocStructure(esText)

	if !slices.Equal(enStruct.headingLevels, esStruct.headingLevels) {
		t.Errorf("heading structure mismatch between README.md and README.es.md:\n  en=%v\n  es=%v",
			enStruct.headingLevels, esStruct.headingLevels)
	}
	if enStruct.tableRows != esStruct.tableRows {
		t.Errorf("table row count mismatch: README.md=%d, README.es.md=%d",
			enStruct.tableRows, esStruct.tableRows)
	}
	if enStruct.fencedBlocks != esStruct.fencedBlocks {
		t.Errorf("fenced code block count mismatch: README.md=%d, README.es.md=%d",
			enStruct.fencedBlocks, esStruct.fencedBlocks)
	}
	if !slices.Equal(enStruct.flags, esStruct.flags) {
		t.Errorf("documented CLI flags mismatch:\n  en=%v\n  es=%v",
			enStruct.flags, esStruct.flags)
	}
	if !slices.Equal(enStruct.shortLongFlags, esStruct.shortLongFlags) {
		t.Errorf("documented short+long CLI flags mismatch:\n  en=%v\n  es=%v",
			enStruct.shortLongFlags, esStruct.shortLongFlags)
	}
	if !slices.Equal(enStruct.envVars, esStruct.envVars) {
		t.Errorf("documented env vars mismatch:\n  en=%v\n  es=%v",
			enStruct.envVars, esStruct.envVars)
	}
	if !slices.Equal(enStruct.yamlKeys, esStruct.yamlKeys) {
		t.Errorf("documented config.yaml keys mismatch:\n  en=%v\n  es=%v",
			enStruct.yamlKeys, esStruct.yamlKeys)
	}
}

type manStructure struct {
	shCount        int
	ssCount        int
	subcommands    []string
	flags          []string
	shortLongFlags []string
	envVars        []string
	yamlKeys       []string
}

var (
	manFontEscapeRe  = regexp.MustCompile(`\\f[BIPR]`)
	manShortLongRe   = regexp.MustCompile(`(-[A-Za-z], --[a-z0-9-]+)`)
	manMacroPrefixRe = regexp.MustCompile(`^\.(BR|BI|RB|RI|IR)\s+`)
)

func renderRoffMacroArgs(line string) string {
	rest := manMacroPrefixRe.ReplaceAllString(line, "")
	if rest == line {
		return line
	}
	var out strings.Builder
	inQuote := false
	for i := 0; i < len(rest); i++ {
		ch := rest[i]
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && (ch == ' ' || ch == '\t') {
			continue
		}
		out.WriteByte(ch)
	}
	return out.String()
}

func parseManStructure(content string) manStructure {
	var st manStructure
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	inExample := false
	inConfigSH := false
	flagSet := map[string]bool{}
	shortLongSet := map[string]bool{}
	envSet := map[string]bool{}
	yamlKeySet := map[string]bool{}
	subSet := map[string]bool{}

	for _, rawLine := range lines {
		line := strings.ReplaceAll(rawLine, `\-`, "-")
		line = strings.ReplaceAll(line, `\e`, `\`)
		line = manFontEscapeRe.ReplaceAllString(line, "")
		trimmed := strings.TrimSpace(line)

		switch {
		case strings.HasPrefix(trimmed, ".SH "):
			st.shCount++
			shName := strings.TrimSpace(strings.TrimPrefix(trimmed, ".SH "))
			inConfigSH = shName == "CONFIGURATION" || shName == "CONFIGURACIÓN"
		case strings.HasPrefix(trimmed, ".SS "):
			st.ssCount++
			sub := strings.TrimSpace(strings.TrimPrefix(trimmed, ".SS "))
			subSet[sub] = true
		case trimmed == ".EX":
			inExample = true
			continue
		case trimmed == ".EE":
			inExample = false
			continue
		}

		if inExample && inConfigSH {
			if m := yamlKeyRe.FindStringSubmatch(line); len(m) == 2 {
				yamlKeySet[m[1]] = true
			}
		}

		rendered := renderRoffMacroArgs(line)
		for _, f := range flagRe.FindAllString(rendered, -1) {
			flagSet[f] = true
		}
		for _, m := range manShortLongRe.FindAllStringSubmatch(rendered, -1) {
			if len(m) == 2 {
				shortLongSet[m[1]] = true
			}
		}
		for _, ev := range envVarRe.FindAllString(rendered, -1) {
			envSet[ev] = true
		}
	}

	for k := range subSet {
		st.subcommands = append(st.subcommands, k)
	}
	for k := range flagSet {
		st.flags = append(st.flags, k)
	}
	for k := range shortLongSet {
		st.shortLongFlags = append(st.shortLongFlags, k)
	}
	for k := range envSet {
		st.envVars = append(st.envVars, k)
	}
	for k := range yamlKeySet {
		st.yamlKeys = append(st.yamlKeys, k)
	}
	sort.Strings(st.subcommands)
	sort.Strings(st.flags)
	sort.Strings(st.shortLongFlags)
	sort.Strings(st.envVars)
	sort.Strings(st.yamlKeys)
	return st
}

func TestManPageSync(t *testing.T) {
	enManPath := filepath.Join("..", "..", "docs", "man", "man1", "agysync.1")
	esManPath := filepath.Join("..", "..", "docs", "man", "es", "man1", "agysync.1")

	enManBytes, err := os.ReadFile(enManPath)
	if err != nil {
		t.Fatalf("read %s: %v", enManPath, err)
	}
	esManBytes, err := os.ReadFile(esManPath)
	if err != nil {
		t.Fatalf("read %s: %v", esManPath, err)
	}

	enMan := string(enManBytes)
	esMan := string(esManBytes)

	if enMan != manpages.EN {
		t.Errorf("embedded EN man page does not match %s", enManPath)
	}
	if esMan != manpages.ES {
		t.Errorf("embedded ES man page does not match %s", esManPath)
	}

	forbidden := []string{"brian", "gentoo", "linux_stuff", "bgaitanc/antigravity-sync-data", "96068d70"}
	for _, tc := range []struct {
		name string
		path string
		text string
	}{
		{"EN man page", enManPath, enMan},
		{"ES man page", esManPath, esMan},
	} {
		if !strings.HasPrefix(tc.text, ".TH AGYSYNC 1 ") {
			t.Errorf("%s must start with '.TH AGYSYNC 1 '", tc.name)
		}
		norm := strings.ReplaceAll(tc.text, "\r\n", "\n")
		lines := strings.Split(strings.TrimSuffix(norm, "\n"), "\n")
		for idx, l := range lines {
			if strings.TrimSpace(l) == "" {
				t.Errorf("%s has raw blank line at line %d (use .PP instead)", tc.name, idx+1)
			}
			if strings.Contains(l, "--") {
				t.Errorf("%s has unescaped '--' at line %d (%q); use '\\-\\-' in roff", tc.name, idx+1, l)
			}
		}
		lower := strings.ToLower(tc.text)
		for _, needle := range forbidden {
			if strings.Contains(lower, needle) {
				t.Errorf("%s contains personal/local reference %q", tc.name, needle)
			}
		}
	}

	enManStruct := parseManStructure(enMan)
	esManStruct := parseManStructure(esMan)

	if enManStruct.shCount != esManStruct.shCount {
		t.Errorf("man .SH section count mismatch: en=%d, es=%d", enManStruct.shCount, esManStruct.shCount)
	}
	if enManStruct.ssCount != esManStruct.ssCount {
		t.Errorf("man .SS subsection count mismatch: en=%d, es=%d", enManStruct.ssCount, esManStruct.ssCount)
	}
	if !slices.Equal(enManStruct.subcommands, esManStruct.subcommands) {
		t.Errorf("man subcommands mismatch:\n  en=%v\n  es=%v", enManStruct.subcommands, esManStruct.subcommands)
	}
	wantSubcommands := []string{
		"config", "doctor", "export-md", "help", "ignore", "init",
		"man", "merge-projects", "pull", "push", "restore-backup", "status", "ui", "version",
	}
	if !slices.Equal(enManStruct.subcommands, wantSubcommands) {
		t.Errorf("documented man subcommands = %v, want %v", enManStruct.subcommands, wantSubcommands)
	}
	if !slices.Equal(enManStruct.flags, esManStruct.flags) {
		t.Errorf("man CLI flags mismatch:\n  en=%v\n  es=%v", enManStruct.flags, esManStruct.flags)
	}
	if !slices.Equal(enManStruct.shortLongFlags, esManStruct.shortLongFlags) {
		t.Errorf("man short+long CLI flags mismatch:\n  en=%v\n  es=%v", enManStruct.shortLongFlags, esManStruct.shortLongFlags)
	}
	if !slices.Equal(enManStruct.envVars, esManStruct.envVars) {
		t.Errorf("man env vars mismatch:\n  en=%v\n  es=%v", enManStruct.envVars, esManStruct.envVars)
	}
	if !slices.Equal(enManStruct.yamlKeys, esManStruct.yamlKeys) {
		t.Errorf("man config.yaml keys mismatch:\n  en=%v\n  es=%v", enManStruct.yamlKeys, esManStruct.yamlKeys)
	}

	readmeBytes, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatalf("read README.md: %v", err)
	}
	readmeStruct := parseDocStructure(string(readmeBytes))
	var readmeFlags []string
	for _, f := range readmeStruct.flags {
		if f != "---" {
			readmeFlags = append(readmeFlags, f)
		}
	}
	if !slices.Equal(enManStruct.flags, readmeFlags) {
		t.Errorf("CLI flags mismatch between EN man page and README.md:\n  man=%v\n  readme=%v",
			enManStruct.flags, readmeFlags)
	}
	if !slices.Equal(enManStruct.shortLongFlags, readmeStruct.shortLongFlags) {
		t.Errorf("short+long CLI flags mismatch between EN man page and README.md:\n  man=%v\n  readme=%v",
			enManStruct.shortLongFlags, readmeStruct.shortLongFlags)
	}
	if !slices.Equal(enManStruct.envVars, readmeStruct.envVars) {
		t.Errorf("AGYSYNC_* env vars mismatch between EN man page and README.md:\n  man=%v\n  readme=%v",
			enManStruct.envVars, readmeStruct.envVars)
	}
	if !slices.Equal(enManStruct.yamlKeys, readmeStruct.yamlKeys) {
		t.Errorf("config.yaml keys mismatch between EN man page and README.md:\n  man=%v\n  readme=%v",
			enManStruct.yamlKeys, readmeStruct.yamlKeys)
	}

	if mandocBin, err := exec.LookPath("mandoc"); err == nil {
		for _, p := range []string{enManPath, esManPath} {
			cmd := exec.Command(mandocBin, "-T", "lint", "-W", "warning", p)
			out, lintErr := cmd.CombinedOutput()
			if lintErr != nil || len(strings.TrimSpace(string(out))) > 0 {
				t.Errorf("mandoc lint failed for %s (err=%v): %s", p, lintErr, string(out))
			}
		}
	}
}
