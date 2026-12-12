package repo

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const defaultGitTimeout = 5 * time.Minute

// Manager handles host-side bare mirrors and isolated standalone workspace checkouts.
type Manager struct {
	dataDir    string
	gitTimeout time.Duration
}

type ManagerOption func(*Manager)

func WithGitTimeout(d time.Duration) ManagerOption {
	return func(m *Manager) {
		m.gitTimeout = d
	}
}

func NewManager(dataDir string, opts ...ManagerOption) (*Manager, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("repo manager dataDir is required")
	}
	absDir, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, fmt.Errorf("resolving dataDir: %w", err)
	}
	for _, sub := range []string{"mirrors", "workspaces"} {
		if err := os.MkdirAll(filepath.Join(absDir, sub), 0o750); err != nil {
			return nil, fmt.Errorf("creating %s directory: %w", sub, err)
		}
	}

	m := &Manager{
		dataDir:    absDir,
		gitTimeout: defaultGitTimeout,
	}
	for _, opt := range opts {
		opt(m)
	}
	return m, nil
}

// MirrorPath returns the deterministic host path for a repository's bare mirror.
func (m *Manager) MirrorPath(repoID string) string {
	safe := sanitizePathSegment(repoID)
	return filepath.Join(m.dataDir, "mirrors", safe+".git")
}

// WorkspacePath returns the deterministic host path for a workspace's standalone repo checkout.
func (m *Manager) WorkspacePath(workspaceID string) string {
	safe := sanitizePathSegment(workspaceID)
	return filepath.Join(m.dataDir, "workspaces", safe, "repo")
}

// SyncMirror clones or updates a host-only bare mirror without persisting auth tokens into .git/config.
func (m *Manager) SyncMirror(ctx context.Context, repoID, cloneURL, token string) (string, error) {
	if repoID == "" || cloneURL == "" {
		return "", errors.New("repoID and cloneURL are required")
	}

	mirrorPath := m.MirrorPath(repoID)
	env := gitAuthEnv(cloneURL, token)

	if _, err := os.Stat(filepath.Join(mirrorPath, "HEAD")); err == nil {
		if _, err := m.runGit(ctx, env, "--git-dir", mirrorPath, "remote", "update", "--prune"); err != nil {
			return "", fmt.Errorf("updating mirror for %s: %w", repoID, err)
		}
		return mirrorPath, nil
	}

	_ = os.RemoveAll(mirrorPath)
	if _, err := m.runGit(ctx, env, "clone", "--mirror", cloneURL, mirrorPath); err != nil {
		_ = os.RemoveAll(mirrorPath)
		return "", fmt.Errorf("cloning mirror for %s: %w", repoID, err)
	}

	return mirrorPath, nil
}

type CheckoutOptions struct {
	MirrorPath     string
	WorkspaceID    string
	DefaultBranch  string
	BranchName     string
	ExistingBranch bool
}

type CheckoutResult struct {
	WorkspacePath string
	HeadSHA       string
}

// CheckoutWorkspace creates a standalone local clone (never a host-linked git worktree)
// so Docker containers can run git commands safely without host .git exposure.
func (m *Manager) CheckoutWorkspace(ctx context.Context, opts CheckoutOptions) (CheckoutResult, error) {
	if opts.MirrorPath == "" || opts.WorkspaceID == "" {
		return CheckoutResult{}, errors.New("mirrorPath and workspaceID are required")
	}

	wsPath := m.WorkspacePath(opts.WorkspaceID)
	wsRoot := filepath.Dir(wsPath)
	if err := os.RemoveAll(wsRoot); err != nil {
		return CheckoutResult{}, fmt.Errorf("clearing workspace directory: %w", err)
	}
	if err := os.MkdirAll(wsRoot, 0o750); err != nil {
		return CheckoutResult{}, fmt.Errorf("creating workspace parent directory: %w", err)
	}

	cloneBranch := opts.DefaultBranch
	if opts.ExistingBranch && opts.BranchName != "" {
		cloneBranch = opts.BranchName
	}

	cloneArgs := []string{"clone", "--no-hardlinks"}
	if cloneBranch != "" {
		cloneArgs = append(cloneArgs, "--branch", cloneBranch)
	}
	cloneArgs = append(cloneArgs, opts.MirrorPath, wsPath)

	if _, err := m.runGit(ctx, nil, cloneArgs...); err != nil {
		return CheckoutResult{}, fmt.Errorf("cloning standalone workspace: %w", err)
	}

	if opts.BranchName != "" && !opts.ExistingBranch {
		if _, err := m.runGit(ctx, nil, "-C", wsPath, "checkout", "-b", opts.BranchName); err != nil {
			return CheckoutResult{}, fmt.Errorf("creating branch %q: %w", opts.BranchName, err)
		}
	}

	// Remove the local mirror remote so the container never sees host mirror paths.
	_, _ = m.runGit(ctx, nil, "-C", wsPath, "remote", "remove", "origin")

	shaOut, err := m.runGit(ctx, nil, "-C", wsPath, "rev-parse", "HEAD")
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("resolving workspace HEAD SHA: %w", err)
	}

	return CheckoutResult{
		WorkspacePath: wsPath,
		HeadSHA:       strings.TrimSpace(shaOut),
	}, nil
}

// CleanupWorkspace deletes a task workspace directory after verifying root containment.
func (m *Manager) CleanupWorkspace(workspacePath string) error {
	if strings.TrimSpace(workspacePath) == "" {
		return nil
	}
	workspacesRoot := filepath.Join(m.dataDir, "workspaces")
	cleaned := filepath.Clean(workspacePath)

	// Normalize if caller passed .../workspaces/<id>/repo; remove .../workspaces/<id>.
	if filepath.Base(cleaned) == "repo" {
		cleaned = filepath.Dir(cleaned)
	}

	rel, err := filepath.Rel(workspacesRoot, cleaned)
	if err != nil {
		return fmt.Errorf("checking workspace containment: %w", err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("refusing to delete path outside workspaces root: %q", workspacePath)
	}

	if err := os.RemoveAll(cleaned); err != nil {
		return fmt.Errorf("removing workspace %q: %w", cleaned, err)
	}
	return nil
}

func (m *Manager) runGit(ctx context.Context, extraEnv []string, args ...string) (string, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, m.gitTimeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.Env = append(cmd.Env, extraEnv...)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return "", fmt.Errorf("git %s failed: %w (%s)", strings.Join(args, " "), err, msg)
	}
	return stdout.String(), nil
}

func gitAuthEnv(cloneURL, token string) []string {
	if token == "" || !strings.HasPrefix(cloneURL, "https://") {
		return nil
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
	return []string{
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.extraheader",
		"GIT_CONFIG_VALUE_0=AUTHORIZATION: basic " + encoded,
	}
}

func sanitizePathSegment(raw string) string {
	replacer := strings.NewReplacer("/", "_", "\\", "_", "..", "_", " ", "_")
	cleaned := replacer.Replace(strings.TrimSpace(raw))
	if cleaned == "" {
		return "unknown"
	}
	return cleaned
}
