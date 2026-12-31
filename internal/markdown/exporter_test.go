package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bgaitanc/agysync/internal/store"
)

func TestExportAllEventTypesLargeLineAndRenameCleanup(t *testing.T) {
	tmp := t.TempDir()
	brainDir := filepath.Join(tmp, "brain", "96068d70-bd71-46f0-89b2-9951943978ae")
	logsDir := filepath.Join(brainDir, ".system_generated", "logs")
	archiveDir := filepath.Join(tmp, "archive")

	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Build a >100KB payload line to verify bufio.Reader handles arbitrarily large lines cleanly.
	hugeContent := "Hola mundo " + strings.Repeat("x", 110*1024)
	jsonl := strings.Join([]string{
		`{"step_index":0,"type":"SYSTEM_MESSAGE","created_at":"2026-12-08T10:00:00Z","content":"internal system prompt"}`,
		`{"step_index":1,"type":"USER_INPUT","created_at":"2026-12-08T10:01:00Z","content":` + jsonQuote(hugeContent) + `,"media":[{"mime_type":"image/png","uri":"file:///tmp/screen.png"}]}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-12-08T10:01:05Z","model":"gemini-pro","thinking":"step-by-step thought","tool_calls":[{"name":"read_file","args":{"Path":"/tmp/a.go"}}],"content":"He revisado el archivo."}`,
		`{"step_index":3,"type":"GENERIC","created_at":"2026-12-08T10:01:06Z","content":"raw command stdout"}`,
		`{"step_index":4,"type":"CHECKPOINT","created_at":"2026-12-08T10:02:00Z","content":"Plan aprobado"}`,
	}, "\n") + "\n"

	if err := os.WriteFile(filepath.Join(logsDir, "transcript_full.jsonl"), []byte(jsonl), 0o644); err != nil {
		t.Fatal(err)
	}

	sum := &store.SummaryRecord{
		ConversationID:    "96068d70-bd71-46f0-89b2-9951943978ae",
		Title:             "Diseño: Herramienta <Go> / Windows?",
		StepCount:         5,
		LastModifiedTime:  "2026-12-08 10:05:00+00:00",
		LastUserInputTime: "2026-12-08 10:01:00+00:00",
	}

	out1, err := ExportConversation(ExportOptions{
		Summary:         sum,
		ProjectName:     "antigravity-backup",
		BrainDir:        brainDir,
		ArchiveRoot:     archiveDir,
		IncludeThinking: false,
	})
	if err != nil {
		t.Fatalf("ExportConversation failed: %v", err)
	}

	body1, err := os.ReadFile(out1)
	if err != nil {
		t.Fatal(err)
	}
	s1 := string(body1)
	if !strings.Contains(s1, "- **Project:**") || !strings.Contains(s1, "## User") || !strings.Contains(s1, "## Assistant") || !strings.Contains(s1, "<summary>Tools (1)</summary>") {
		t.Fatalf("missing expected English markdown headers")
	}
	if !strings.Contains(s1, "He revisado el archivo.") || !strings.Contains(s1, "read_file") || !strings.Contains(s1, "Plan aprobado") {
		t.Fatalf("missing expected markdown sections")
	}
	if !strings.Contains(s1, strings.Repeat("x", 1000)) {
		t.Fatalf("large line content missing")
	}
	if strings.Contains(s1, "internal system prompt") || strings.Contains(s1, "raw command stdout") {
		t.Fatalf("SYSTEM_MESSAGE or GENERIC should be excluded")
	}
	if strings.Contains(s1, "step-by-step thought") {
		t.Fatalf("thinking should be omitted when IncludeThinking=false")
	}

	// Verify filename is safe on Windows (no : < > ? * / etc in basename)
	base := filepath.Base(out1)
	if strings.ContainsAny(base, `<>:"/\|?*`) {
		t.Fatalf("unsafe Windows filename: %q", base)
	}

	// Now rename title + toggle IncludeThinking=true: old file must be cleaned up.
	sum.Title = "Nuevo Título Final"
	out2, err := ExportConversation(ExportOptions{
		Summary:         sum,
		ProjectName:     "antigravity-backup",
		BrainDir:        brainDir,
		ArchiveRoot:     archiveDir,
		IncludeThinking: true,
	})
	if err != nil {
		t.Fatalf("second ExportConversation failed: %v", err)
	}
	if out1 == out2 {
		t.Fatalf("expected new path after rename")
	}
	if _, err := os.Stat(out1); !os.IsNotExist(err) {
		t.Fatalf("expected old renamed markdown %q to be deleted", out1)
	}
	body2, _ := os.ReadFile(out2)
	if !strings.Contains(string(body2), "<summary>Thinking</summary>") || !strings.Contains(string(body2), "step-by-step thought") {
		t.Fatalf("expected thinking when IncludeThinking=true")
	}
}

func TestSanitizeSlugWindowsReserved(t *testing.T) {
	if got := SanitizeSlug("CON", 40, "fallback"); got == "con" {
		t.Fatalf("expected Windows reserved name escaped, got %q", got)
	}
	if got := SanitizeSlug("Español: Año / Día", 40, "fallback"); got != "espanol-ano-dia" {
		t.Fatalf("got %q, want espanol-ano-dia", got)
	}
}

func TestRemoveArchivedConversationCleansEmptyDirs(t *testing.T) {
	tmp := t.TempDir()
	archiveDir := filepath.Join(tmp, "archive")

	dropID := "11111111-2222-3333-4444-555555555555"
	keepID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"

	if _, err := ExportConversation(ExportOptions{
		Summary: &store.SummaryRecord{
			ConversationID:   dropID,
			Title:            "Drop Me",
			LastModifiedTime: "2026-12-08 10:00:00+00:00",
		},
		ProjectName: "empty-proj",
		ArchiveRoot: archiveDir,
	}); err != nil {
		t.Fatal(err)
	}
	keepPath, err := ExportConversation(ExportOptions{
		Summary: &store.SummaryRecord{
			ConversationID:   keepID,
			Title:            "Keep Me",
			LastModifiedTime: "2026-12-08 10:00:00+00:00",
		},
		ProjectName: "kept-proj",
		ArchiveRoot: archiveDir,
	})
	if err != nil {
		t.Fatal(err)
	}

	removed, err := RemoveArchivedConversation(archiveDir, dropID)
	if err != nil {
		t.Fatalf("RemoveArchivedConversation failed: %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Stat(filepath.Join(archiveDir, "empty-proj")); !os.IsNotExist(err) {
		t.Fatalf("expected empty-proj subdir to be cleaned up")
	}
	if _, err := os.Stat(keepPath); err != nil {
		t.Fatalf("expected sibling conversation %q to remain: %v", keepPath, err)
	}
	if _, err := os.Stat(archiveDir); err != nil {
		t.Fatalf("expected archive root %q to remain: %v", archiveDir, err)
	}
}

func TestIndexArchiveSubdirsAndCleanupEmptyDir(t *testing.T) {
	tmp := t.TempDir()
	archiveDir := filepath.Join(tmp, "archive")
	cid := "54a6e623-8be2-4d2f-b983-d9446d91a18b"
	sum := &store.SummaryRecord{
		ConversationID:   cid,
		Title:            "Initial Chat",
		LastModifiedTime: "2026-12-08 10:00:00+00:00",
	}

	oldPath, err := ExportConversation(ExportOptions{
		Summary:     sum,
		ProjectName: "Old/Name",
		ArchiveRoot: archiveDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	idx := IndexArchiveSubdirs(archiveDir)
	if got := idx["54a6e623"]; got != "old-name" {
		t.Fatalf("IndexArchiveSubdirs[54a6e623] = %q, want old-name", got)
	}

	newPath, err := ExportConversation(ExportOptions{
		Summary:     sum,
		ProjectName: "new-name",
		ArchiveRoot: archiveDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldPath); !os.IsNotExist(err) {
		t.Fatalf("expected old markdown removed: %q", oldPath)
	}
	if _, err := os.Stat(filepath.Join(archiveDir, "old-name")); !os.IsNotExist(err) {
		t.Fatalf("expected empty old project dir removed")
	}
	if _, err := os.Stat(newPath); err != nil {
		t.Fatalf("expected new markdown to exist: %v", err)
	}
	if _, err := os.Stat(archiveDir); err != nil {
		t.Fatalf("archive root must remain: %v", err)
	}
}

func jsonQuote(s string) string {
	b := strings.ReplaceAll(s, `\`, `\\`)
	b = strings.ReplaceAll(b, `"`, `\"`)
	return `"` + b + `"`
}
