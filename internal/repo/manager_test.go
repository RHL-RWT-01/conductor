package repo

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestManagerSyncMirrorAndStandaloneCheckout(t *testing.T) {
	ctx := context.Background()
	originDir := createLocalGitRepo(t)

	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	mirrorPath, err := mgr.SyncMirror(ctx, "repo_test1", originDir, "")
	if err != nil {
		t.Fatalf("SyncMirror initial: %v", err)
	}

	// Re-sync should succeed via remote update.
	if _, err := mgr.SyncMirror(ctx, "repo_test1", originDir, ""); err != nil {
		t.Fatalf("SyncMirror update: %v", err)
	}

	res, err := mgr.CheckoutWorkspace(ctx, CheckoutOptions{
		MirrorPath:    mirrorPath,
		WorkspaceID:   "ws_1",
		DefaultBranch: "main",
		BranchName:    "factory/baseline",
	})
	if err != nil {
		t.Fatalf("CheckoutWorkspace: %v", err)
	}
	if len(res.HeadSHA) < 7 {
		t.Fatalf("expected valid commit SHA, got %q", res.HeadSHA)
	}

	// Verify .git is a real standalone directory (not a worktree file pointing to host mirror).
	dotGitInfo, err := os.Stat(filepath.Join(res.WorkspacePath, ".git"))
	if err != nil {
		t.Fatalf("stat .git: %v", err)
	}
	if !dotGitInfo.IsDir() {
		t.Fatal("expected standalone .git directory, got file (worktree pointer)")
	}

	// Verify origin remote was removed so host mirror path is not leaked to sandbox.
	out, err := exec.Command("git", "-C", res.WorkspacePath, "remote").Output()
	if err != nil {
		t.Fatalf("git remote: %v", err)
	}
	if strings.TrimSpace(string(out)) != "" {
		t.Fatalf("expected no git remotes in standalone workspace, got %q", string(out))
	}

	if err := mgr.CleanupWorkspace(res.WorkspacePath); err != nil {
		t.Fatalf("CleanupWorkspace: %v", err)
	}
	if _, err := os.Stat(res.WorkspacePath); !os.IsNotExist(err) {
		t.Fatal("expected workspace directory to be removed")
	}
}

func createLocalGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Factory Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Factory Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	run("init", "-b", "main")
	writeTestFile(t, dir, "go.mod", "module example.com/sample\n\ngo 1.24\n")
	writeTestFile(t, dir, "main.go", "package main\nfunc main() {}\n")
	run("add", ".")
	run("commit", "-m", "initial commit")
	return dir
}
