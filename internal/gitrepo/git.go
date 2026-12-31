package gitrepo

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var (
	// ErrNoOriginRemote indicates the repository has no "origin" remote configured.
	ErrNoOriginRemote = errors.New("no 'origin' remote configured")
	// ErrGitCommitFailed indicates git commit failed (often due to missing user.name/user.email).
	ErrGitCommitFailed = errors.New("git commit failed")
)

const gitAttributesContent = `*.db binary
*.pb binary
*.pbtxt text eol=lf
*.json text eol=lf
*.md text eol=lf
.agysyncignore text eol=lf
`

// CheckGitInstalled verifies git is available in PATH and returns its version string.
func CheckGitInstalled() (string, error) {
	cmd := exec.Command("git", "--version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git not available: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// EnsureRepo makes sure repoPath is an initialized Git repository on branch, cloning from
// remoteURL if repoPath does not exist yet and remoteURL is provided.
func EnsureRepo(repoPath, remoteURL, branch string) error {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	gitDir := filepath.Join(repoPath, ".git")
	if _, err := os.Stat(gitDir); os.IsNotExist(err) {
		if strings.TrimSpace(remoteURL) != "" {
			if err := os.MkdirAll(filepath.Dir(repoPath), 0o755); err != nil {
				return fmt.Errorf("create parent dir for repo: %w", err)
			}
			if _, err := runGit("", "clone", remoteURL, repoPath); err != nil {
				return fmt.Errorf("git clone %q: %w", remoteURL, err)
			}
		} else {
			if err := os.MkdirAll(repoPath, 0o755); err != nil {
				return fmt.Errorf("create repo dir %q: %w", repoPath, err)
			}
			if _, err := runGit(repoPath, "init", "-b", branch); err != nil {
				if _, err2 := runGit(repoPath, "init"); err2 != nil {
					return fmt.Errorf("git init %q: %w", repoPath, err2)
				}
			}
		}
	}

	// Ensure an unborn repository (or freshly cloned empty repo) is on the configured branch.
	if _, err := runGit(repoPath, "rev-parse", "--verify", "HEAD"); err != nil {
		hasBranch, bErr := HasRemoteBranch(repoPath, "origin", branch)
		if bErr == nil && hasBranch {
			if _, err := runGit(repoPath, "checkout", "-B", branch, "origin/"+branch); err != nil {
				return fmt.Errorf("git checkout -B %s origin/%s: %w", branch, branch, err)
			}
		} else {
			if _, err := runGit(repoPath, "checkout", "-B", branch); err != nil {
				return fmt.Errorf("git checkout -B %s: %w", branch, err)
			}
		}
	}

	return ensureGitAttributes(repoPath)
}

func ensureGitAttributes(repoPath string) error {
	attrPath := filepath.Join(repoPath, ".gitattributes")
	if existing, err := os.ReadFile(attrPath); err == nil && len(existing) > 0 {
		return nil
	}
	return os.WriteFile(attrPath, []byte(gitAttributesContent), 0o644)
}

// HasRemote reports whether remoteName (e.g. "origin") is configured in repoPath.
func HasRemote(repoPath, remoteName string) bool {
	_, err := runGit(repoPath, "remote", "get-url", remoteName)
	return err == nil
}

// RemoteURL returns the configured URL for remoteName (e.g. "origin") in repoPath.
func RemoteURL(repoPath, remoteName string) (string, error) {
	out, err := runGit(repoPath, "remote", "get-url", remoteName)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// HasRemoteBranch checks whether origin/<branch> already has commits on the remote.
func HasRemoteBranch(repoPath, remoteName, branch string) (bool, error) {
	out, err := runGit(repoPath, "ls-remote", "--heads", remoteName, branch)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// PullRebase fetches and rebases branch from origin if origin exists and has branch commits.
func PullRebase(repoPath, branch string) error {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	if !HasRemote(repoPath, "origin") {
		return nil
	}
	hasBranch, err := HasRemoteBranch(repoPath, "origin", branch)
	if err != nil {
		return fmt.Errorf("check remote branch %s: %w", branch, err)
	}
	if !hasBranch {
		// Newly created empty GitHub repository: nothing to pull yet.
		return nil
	}
	if _, err := runGit(repoPath, "rev-parse", "--verify", "HEAD"); err != nil {
		if _, err := runGit(repoPath, "fetch", "origin", branch); err != nil {
			return fmt.Errorf("git fetch origin %s: %w", branch, err)
		}
		if _, err := runGit(repoPath, "checkout", "-B", branch, "origin/"+branch); err != nil {
			return fmt.Errorf("git checkout -B %s origin/%s: %w", branch, branch, err)
		}
		return nil
	}
	if _, err := runGit(repoPath, "pull", "--rebase", "--autostash", "origin", branch); err != nil {
		return fmt.Errorf("git pull --rebase origin %s: %w", branch, err)
	}
	return nil
}

// StageAndCommit stages all changes in repoPath and creates a commit when there are changes.
func StageAndCommit(repoPath, _, message string) (bool, error) {
	if _, err := runGit(repoPath, "add", "-A"); err != nil {
		return false, fmt.Errorf("git add: %w", err)
	}
	st, err := runGit(repoPath, "status", "--porcelain")
	if err != nil {
		return false, fmt.Errorf("git status: %w", err)
	}
	if strings.TrimSpace(st) == "" {
		return false, nil
	}
	if strings.TrimSpace(message) == "" {
		message = "agysync: sync conversations"
	}
	if _, err := runGit(repoPath, "commit", "-m", message); err != nil {
		return false, fmt.Errorf("%w (check git config user.name and user.email): %w", ErrGitCommitFailed, err)
	}
	return true, nil
}

// PushBranch pushes branch to the origin remote when configured.
func PushBranch(repoPath, branch string) error {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	if !HasRemote(repoPath, "origin") {
		return nil
	}
	if _, err := runGit(repoPath, "push", "-u", "origin", branch); err != nil {
		return fmt.Errorf("git push origin %s: %w", branch, err)
	}
	return nil
}

// CommitAndPush stages all changes in repoPath, commits if there are staged changes,
// and optionally pushes to origin/<branch>.
func CommitAndPush(repoPath, branch, message string, doPush bool) (bool, error) {
	committed, err := StageAndCommit(repoPath, branch, message)
	if err != nil {
		return false, err
	}
	if doPush {
		if err := PushBranch(repoPath, branch); err != nil {
			return committed, err
		}
	}
	return committed, nil
}

// CheckRemoteAccess verifies remote connectivity using git ls-remote.
func CheckRemoteAccess(repoPath string) error {
	if !HasRemote(repoPath, "origin") {
		return fmt.Errorf("%w in %s", ErrNoOriginRemote, repoPath)
	}
	_, err := runGit(repoPath, "ls-remote", "--heads", "origin")
	return err
}

// StatusPorcelain returns git status --porcelain output for repoPath.
func StatusPorcelain(repoPath string) (string, error) {
	return runGit(repoPath, "status", "--porcelain")
}

func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, msg)
	}
	return stdout.String(), nil
}
