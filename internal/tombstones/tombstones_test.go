package tombstones

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadSaveCloneAndEmptyBehavior(t *testing.T) {
	dir := t.TempDir()

	// Missing deletions.json returns empty initialized Store and nil origBytes.
	s, orig, err := Load(dir)
	if err != nil {
		t.Fatalf("Load missing: %v", err)
	}
	if orig != nil {
		t.Fatalf("expected nil origBytes on missing file, got %d bytes", len(orig))
	}
	if !s.IsEmpty() || s.FormatVersion != 1 {
		t.Fatalf("unexpected initial store: %+v", s)
	}

	// Saving an empty store when file doesn't exist should be a no-op.
	changed, err := s.SaveIfChanged(dir, orig)
	if err != nil || changed {
		t.Fatalf("expected no-op save on empty store, got changed=%v err=%v", changed, err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName)); !os.IsNotExist(err) {
		t.Fatalf("deletions.json should not be created when empty")
	}

	now := time.Now().UTC().Truncate(time.Second)
	s.Conversations["conv-1"] = ConversationEntry{DeletedAt: now, Machine: "linux", Title: "Chat 1"}
	s.Projects["proj-1"] = ProjectEntry{DeletedAt: now, Machine: "linux", Name: "Proj 1", FolderURIs: []string{"agysync://root/source/p1"}}
	s.Skills["my-skill"] = SkillEntry{DeletedAt: now, Machine: "linux"}
	s.Customizations["rules/GEMINI.md"] = FileEntry{DeletedAt: now, Machine: "linux"}

	// Clone isolation check.
	cloned := s.Clone()
	cloned.Conversations["conv-2"] = ConversationEntry{DeletedAt: now}
	clonedProj := cloned.Projects["proj-1"]
	clonedProj.FolderURIs[0] = "mutated"
	if _, exists := s.Conversations["conv-2"]; exists {
		t.Fatalf("Clone mutated original Conversations map")
	}
	if s.Projects["proj-1"].FolderURIs[0] != "agysync://root/source/p1" {
		t.Fatalf("Clone mutated original FolderURIs slice")
	}

	// Save writes deletions.json.
	changed, err = s.SaveIfChanged(dir, orig)
	if err != nil || !changed {
		t.Fatalf("SaveIfChanged failed: changed=%v err=%v", changed, err)
	}

	// Reload and verify round-trip + unchanged no-op.
	loaded, orig2, err := Load(dir)
	if err != nil {
		t.Fatalf("Load existing: %v", err)
	}
	if loaded.IsEmpty() || loaded.Conversations["conv-1"].Title != "Chat 1" {
		t.Fatalf("unexpected reloaded store: %+v", loaded)
	}
	changed, err = loaded.SaveIfChanged(dir, orig2)
	if err != nil || changed {
		t.Fatalf("expected unchanged save to return false, got changed=%v err=%v", changed, err)
	}

	// Clearing all tombstones when file already existed should write updated JSON.
	delete(loaded.Conversations, "conv-1")
	delete(loaded.Projects, "proj-1")
	delete(loaded.Skills, "my-skill")
	delete(loaded.Customizations, "rules/GEMINI.md")
	changed, err = loaded.SaveIfChanged(dir, orig2)
	if err != nil || !changed {
		t.Fatalf("expected clearing existing tombstones to save change, got changed=%v err=%v", changed, err)
	}
}

func TestPathTraversalValidators(t *testing.T) {
	safeSingle := []string{"my-skill", "a1b2c3d4-e5f6", "SKILL.md", "foo_bar.1"}
	for _, s := range safeSingle {
		if !IsSafeSingleSegment(s) {
			t.Errorf("IsSafeSingleSegment(%q) = false, want true", s)
		}
	}
	unsafeSingle := []string{"", ".", "..", "a/b", `a\b`, "C:", "foo:bar", "a\x00b"}
	for _, s := range unsafeSingle {
		if IsSafeSingleSegment(s) {
			t.Errorf("IsSafeSingleSegment(%q) = true, want false", s)
		}
	}

	safeRel := []string{"SKILL.md", "skills/my-skill/SKILL.md", "scripts/run.py"}
	for _, p := range safeRel {
		if !IsSafeRelSlashPath(p) {
			t.Errorf("IsSafeRelSlashPath(%q) = false, want true", p)
		}
	}
	unsafeRel := []string{"", "/abs/path", "trailing/", "../escape", "a/../b", `win\path`, "C:/foo", "a//b", "a/./b", "a\x00/b"}
	for _, p := range unsafeRel {
		if IsSafeRelSlashPath(p) {
			t.Errorf("IsSafeRelSlashPath(%q) = true, want false", p)
		}
	}
}
