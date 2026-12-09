package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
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
