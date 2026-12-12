package repo

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitOpsCommitDiffAndStats(t *testing.T) {
	ctx := context.Background()
	originDir := createLocalGitRepo(t)

	mgr, err := NewManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	mirrorPath, err := mgr.SyncMirror(ctx, "repo_ops", originDir, "")
	if err != nil {
		t.Fatalf("SyncMirror: %v", err)
	}

	branch := SlugifyBranchName("task_1234567890", "Add Retry Backoff!")
	if !strings.HasPrefix(branch, "factory/add-retry-backoff-") {
		t.Fatalf("unexpected branch slug: %q", branch)
	}

	ws, err := mgr.CheckoutWorkspace(ctx, CheckoutOptions{
		MirrorPath:    mirrorPath,
		WorkspaceID:   "ws_ops",
		DefaultBranch: "main",
		BranchName:    branch,
	})
	if err != nil {
		t.Fatalf("CheckoutWorkspace: %v", err)
	}

	// Simulate coding agent editing main.go
	if err := os.WriteFile(
		filepath.Join(ws.WorkspacePath, "main.go"),
		[]byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"hi\") }\n"),
		0o644,
	); err != nil {
		t.Fatalf("writing edit: %v", err)
	}

	sha, committed, err := mgr.CommitAllChanges(ctx, ws.WorkspacePath, "task_1234567890", "feat: print greeting")
	if err != nil || !committed || sha == ws.HeadSHA {
		t.Fatalf("CommitAllChanges = (%q, %v, %v)", sha, committed, err)
	}

	files, err := mgr.ListChangedFiles(ctx, ws.WorkspacePath, ws.HeadSHA)
	if err != nil || len(files) != 1 || files[0] != "main.go" {
		t.Fatalf("ListChangedFiles = (%v, %v)", files, err)
	}

	commits, err := mgr.ListCommitsSince(ctx, ws.WorkspacePath, ws.HeadSHA)
	if err != nil || len(commits) != 1 || commits[0] != sha {
		t.Fatalf("ListCommitsSince = (%v, %v)", commits, err)
	}

	stats, err := mgr.GetDiffStats(ctx, ws.WorkspacePath, ws.HeadSHA)
	if err != nil || stats.FilesChanged != 1 || stats.Insertions == 0 {
		t.Fatalf("GetDiffStats = (%+v, %v)", stats, err)
	}

	diff, _, err := mgr.GetDiff(ctx, ws.WorkspacePath, ws.HeadSHA, 8192)
	if err != nil || !strings.Contains(diff, "fmt.Println") {
		t.Fatalf("GetDiff missing edit: %v", err)
	}
}
