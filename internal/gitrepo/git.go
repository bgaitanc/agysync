package gitrepo

import (
	"bytes"
	"context"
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

// Client abstracts Git operations with context cancellation support.
type Client interface {
	CheckGitInstalled(ctx context.Context) (string, error)
	EnsureRepo(ctx context.Context, repoPath, remoteURL, branch string) error
	HasRemote(ctx context.Context, repoPath, remoteName string) bool
	RemoteURL(ctx context.Context, repoPath, remoteName string) (string, error)
	HasRemoteBranch(ctx context.Context, repoPath, remoteName, branch string) (bool, error)
	PullRebase(ctx context.Context, repoPath, branch string) error
	StageAndCommit(ctx context.Context, repoPath, branch, message string) (bool, error)
	PushBranch(ctx context.Context, repoPath, branch string) error
	CommitAndPush(ctx context.Context, repoPath, branch, message string, doPush bool) (bool, error)
	CheckRemoteAccess(ctx context.Context, repoPath string) error
	StatusPorcelain(ctx context.Context, repoPath string) (string, error)
}

// CLIClient executes Git commands via the system git binary.
type CLIClient struct {
	NonInteractive bool
}

// NewCLIClient constructs a CLIClient. When nonInteractive is true, GIT_TERMINAL_PROMPT=0
// is injected so Git fails fast instead of blocking on terminal prompts.
func NewCLIClient(nonInteractive bool) *CLIClient {
	return &CLIClient{NonInteractive: nonInteractive}
}

var defaultClient = NewCLIClient(false)

// CheckGitInstalled verifies git is available in PATH and returns its version string.
func CheckGitInstalled() (string, error) {
	return defaultClient.CheckGitInstalled(context.Background())
}

// CheckGitInstalled verifies git is available in PATH and returns its version string.
func (c *CLIClient) CheckGitInstalled(ctx context.Context) (string, error) {
	cmd := c.commandContext(ctx, "", "--version")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git not available: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// EnsureRepo makes sure repoPath is an initialized Git repository on branch, cloning from
// remoteURL if repoPath does not exist yet and remoteURL is provided.
func EnsureRepo(repoPath, remoteURL, branch string) error {
	return defaultClient.EnsureRepo(context.Background(), repoPath, remoteURL, branch)
}

// EnsureRepo makes sure repoPath is an initialized Git repository on branch, cloning from
// remoteURL if repoPath does not exist yet and remoteURL is provided.
func (c *CLIClient) EnsureRepo(ctx context.Context, repoPath, remoteURL, branch string) error {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	gitDir := filepath.Join(repoPath, ".git")
	if _, err := os.Stat(gitDir); os.IsNotExist(err) {
		if strings.TrimSpace(remoteURL) != "" {
			if err := os.MkdirAll(filepath.Dir(repoPath), 0o755); err != nil {
				return fmt.Errorf("create parent dir for repo: %w", err)
			}
			if _, err := c.runGit(ctx, "", "clone", remoteURL, repoPath); err != nil {
				return fmt.Errorf("git clone %q: %w", remoteURL, err)
			}
		} else {
			if err := os.MkdirAll(repoPath, 0o755); err != nil {
				return fmt.Errorf("create repo dir %q: %w", repoPath, err)
			}
			if _, err := c.runGit(ctx, repoPath, "init", "-b", branch); err != nil {
				if _, err2 := c.runGit(ctx, repoPath, "init"); err2 != nil {
					return fmt.Errorf("git init %q: %w", repoPath, err2)
				}
			}
		}
	}

	// Ensure an unborn repository (or freshly cloned empty repo) is on the configured branch.
	if _, err := c.runGit(ctx, repoPath, "rev-parse", "--verify", "HEAD"); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		hasBranch, bErr := c.HasRemoteBranch(ctx, repoPath, "origin", branch)
		if bErr == nil && hasBranch {
			if _, err := c.runGit(ctx, repoPath, "checkout", "-B", branch, "origin/"+branch); err != nil {
				return fmt.Errorf("git checkout -B %s origin/%s: %w", branch, branch, err)
			}
		} else {
			if _, err := c.runGit(ctx, repoPath, "checkout", "-B", branch); err != nil {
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
	return defaultClient.HasRemote(context.Background(), repoPath, remoteName)
}

// HasRemote reports whether remoteName (e.g. "origin") is configured in repoPath.
func (c *CLIClient) HasRemote(ctx context.Context, repoPath, remoteName string) bool {
	_, err := c.runGit(ctx, repoPath, "remote", "get-url", remoteName)
	return err == nil
}

// RemoteURL returns the configured URL for remoteName (e.g. "origin") in repoPath.
func RemoteURL(repoPath, remoteName string) (string, error) {
	return defaultClient.RemoteURL(context.Background(), repoPath, remoteName)
}

// RemoteURL returns the configured URL for remoteName (e.g. "origin") in repoPath.
func (c *CLIClient) RemoteURL(ctx context.Context, repoPath, remoteName string) (string, error) {
	out, err := c.runGit(ctx, repoPath, "remote", "get-url", remoteName)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// HasRemoteBranch checks whether origin/<branch> already has commits on the remote.
func HasRemoteBranch(repoPath, remoteName, branch string) (bool, error) {
	return defaultClient.HasRemoteBranch(context.Background(), repoPath, remoteName, branch)
}

// HasRemoteBranch checks whether origin/<branch> already has commits on the remote.
func (c *CLIClient) HasRemoteBranch(ctx context.Context, repoPath, remoteName, branch string) (bool, error) {
	out, err := c.runGit(ctx, repoPath, "ls-remote", "--heads", remoteName, branch)
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}

// PullRebase fetches and rebases branch from origin if origin exists and has branch commits.
func PullRebase(repoPath, branch string) error {
	return defaultClient.PullRebase(context.Background(), repoPath, branch)
}

// PullRebase fetches and rebases branch from origin if origin exists and has branch commits.
func (c *CLIClient) PullRebase(ctx context.Context, repoPath, branch string) error {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	if !c.HasRemote(ctx, repoPath, "origin") {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
	hasBranch, err := c.HasRemoteBranch(ctx, repoPath, "origin", branch)
	if err != nil {
		return fmt.Errorf("check remote branch %s: %w", branch, err)
	}
	if !hasBranch {
		// Newly created empty GitHub repository: nothing to pull yet.
		return nil
	}
	if _, err := c.runGit(ctx, repoPath, "rev-parse", "--verify", "HEAD"); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := c.runGit(ctx, repoPath, "fetch", "origin", branch); err != nil {
			return fmt.Errorf("git fetch origin %s: %w", branch, err)
		}
		if _, err := c.runGit(ctx, repoPath, "checkout", "-B", branch, "origin/"+branch); err != nil {
			return fmt.Errorf("git checkout -B %s origin/%s: %w", branch, branch, err)
		}
		return nil
	}
	if _, err := c.runGit(ctx, repoPath, "pull", "--rebase", "--autostash", "origin", branch); err != nil {
		return fmt.Errorf("git pull --rebase origin %s: %w", branch, err)
	}
	return nil
}

// StageAndCommit stages all changes in repoPath and creates a commit when there are changes.
func StageAndCommit(repoPath, branch, message string) (bool, error) {
	return defaultClient.StageAndCommit(context.Background(), repoPath, branch, message)
}

// StageAndCommit stages all changes in repoPath and creates a commit when there are changes.
func (c *CLIClient) StageAndCommit(ctx context.Context, repoPath, _, message string) (bool, error) {
	if _, err := c.runGit(ctx, repoPath, "add", "-A"); err != nil {
		return false, fmt.Errorf("git add: %w", err)
	}
	st, err := c.runGit(ctx, repoPath, "status", "--porcelain")
	if err != nil {
		return false, fmt.Errorf("git status: %w", err)
	}
	if strings.TrimSpace(st) == "" {
		return false, nil
	}
	if strings.TrimSpace(message) == "" {
		message = "agysync: sync conversations"
	}
	if _, err := c.runGit(ctx, repoPath, "commit", "-m", message); err != nil {
		return false, fmt.Errorf("%w (check git config user.name and user.email): %w", ErrGitCommitFailed, err)
	}
	return true, nil
}

// PushBranch pushes branch to the origin remote when configured.
func PushBranch(repoPath, branch string) error {
	return defaultClient.PushBranch(context.Background(), repoPath, branch)
}

// PushBranch pushes branch to the origin remote when configured.
func (c *CLIClient) PushBranch(ctx context.Context, repoPath, branch string) error {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	if !c.HasRemote(ctx, repoPath, "origin") {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	}
	if _, err := c.runGit(ctx, repoPath, "push", "-u", "origin", branch); err != nil {
		return fmt.Errorf("git push origin %s: %w", branch, err)
	}
	return nil
}

// CommitAndPush stages all changes in repoPath, commits if there are staged changes,
// and optionally pushes to origin/<branch>.
func CommitAndPush(repoPath, branch, message string, doPush bool) (bool, error) {
	return defaultClient.CommitAndPush(context.Background(), repoPath, branch, message, doPush)
}

// CommitAndPush stages all changes in repoPath, commits if there are staged changes,
// and optionally pushes to origin/<branch>.
func (c *CLIClient) CommitAndPush(ctx context.Context, repoPath, branch, message string, doPush bool) (bool, error) {
	committed, err := c.StageAndCommit(ctx, repoPath, branch, message)
	if err != nil {
		return false, err
	}
	if doPush {
		if err := c.PushBranch(ctx, repoPath, branch); err != nil {
			return committed, err
		}
	}
	return committed, nil
}

// CheckRemoteAccess verifies remote connectivity using git ls-remote.
func CheckRemoteAccess(repoPath string) error {
	return defaultClient.CheckRemoteAccess(context.Background(), repoPath)
}

// CheckRemoteAccess verifies remote connectivity using git ls-remote.
func (c *CLIClient) CheckRemoteAccess(ctx context.Context, repoPath string) error {
	if !c.HasRemote(ctx, repoPath, "origin") {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("%w in %s", ErrNoOriginRemote, repoPath)
	}
	_, err := c.runGit(ctx, repoPath, "ls-remote", "--heads", "origin")
	return err
}

// StatusPorcelain returns git status --porcelain output for repoPath.
func StatusPorcelain(repoPath string) (string, error) {
	return defaultClient.StatusPorcelain(context.Background(), repoPath)
}

// StatusPorcelain returns git status --porcelain output for repoPath.
func (c *CLIClient) StatusPorcelain(ctx context.Context, repoPath string) (string, error) {
	return c.runGit(ctx, repoPath, "status", "--porcelain")
}

func (c *CLIClient) commandContext(ctx context.Context, dir string, args ...string) *exec.Cmd {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	if c != nil && c.NonInteractive {
		cmd.Env = withEnvVar(os.Environ(), "GIT_TERMINAL_PROMPT", "0")
	}
	return cmd
}

func withEnvVar(base []string, key, value string) []string {
	prefix := key + "="
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		if strings.HasPrefix(entry, prefix) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, prefix+value)
}

func runGit(dir string, args ...string) (string, error) {
	return defaultClient.runGit(context.Background(), dir, args...)
}

func (c *CLIClient) runGit(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := c.commandContext(ctx, dir, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx != nil && ctx.Err() != nil {
			return "", ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, msg)
	}
	return stdout.String(), nil
}
