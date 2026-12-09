package gitrepo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnsureCloneCommitAndRebaseWithBareRemote(t *testing.T) {
	if _, err := CheckGitInstalled(); err != nil {
		t.Skipf("git not installed: %v", err)
	}

	tmp := t.TempDir()
	bare := filepath.Join(tmp, "remote.git")
	if _, err := runGit("", "init", "--bare", bare); err != nil {
		t.Fatal(err)
	}

	c1 := filepath.Join(tmp, "client1")
	if err := EnsureRepo(c1, bare, "main"); err != nil {
		t.Fatalf("EnsureRepo client1 on empty bare remote failed: %v", err)
	}
	_, _ = runGit(c1, "config", "user.name", "Test")
	_, _ = runGit(c1, "config", "user.email", "test@example.com")

	// Pulling on empty remote should be a clean no-op
	if err := PullRebase(c1, "main"); err != nil {
		t.Fatalf("PullRebase on empty remote failed: %v", err)
	}

	if err := os.WriteFile(filepath.Join(c1, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	committed, err := CommitAndPush(c1, "main", "first", true)
	if err != nil || !committed {
		t.Fatalf("CommitAndPush c1 failed: committed=%v err=%v", committed, err)
	}

	// Second client clones and pulls
	c2 := filepath.Join(tmp, "client2")
	if err := EnsureRepo(c2, bare, "main"); err != nil {
		t.Fatalf("EnsureRepo client2 failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(c2, "a.txt")); err != nil {
		t.Fatalf("expected a.txt in client2: %v", err)
	}

	gotURL, err := RemoteURL(c2, "origin")
	if err != nil {
		t.Fatalf("RemoteURL(c2, origin) failed: %v", err)
	}
	if gotURL != bare {
		t.Fatalf("RemoteURL(c2, origin) = %q, want %q", gotURL, bare)
	}

	noRemote := filepath.Join(tmp, "local-only")
	if err := EnsureRepo(noRemote, "", "main"); err != nil {
		t.Fatalf("EnsureRepo local-only failed: %v", err)
	}
	if _, err := RemoteURL(noRemote, "origin"); err == nil {
		t.Fatalf("expected error from RemoteURL on repo without origin")
	}
}
