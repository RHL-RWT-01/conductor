package repo

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var nonAlnumRegex = regexp.MustCompile(`[^a-z0-9]+`)

// SlugifyBranchName creates a clean, deterministic factory branch name for a task.
func SlugifyBranchName(taskID, title string) string {
	slug := strings.ToLower(strings.TrimSpace(title))
	slug = nonAlnumRegex.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	if len(slug) > 36 {
		slug = strings.Trim(slug[:36], "-")
	}
	suffix := taskID
	if len(suffix) > 12 {
		suffix = suffix[len(suffix)-8:]
	}
	if slug == "" {
		return "factory/" + suffix
	}
	return fmt.Sprintf("factory/%s-%s", slug, suffix)
}

// CommitAllChanges stages and commits any uncommitted edits left in the workspace
// with task-to-commit traceability trailers. Returns (headSHA, committed, error).
func (m *Manager) CommitAllChanges(
	ctx context.Context,
	workspaceDir string,
	taskID string,
	message string,
) (string, bool, error) {
	statusOut, err := m.runGit(ctx, nil, "-C", workspaceDir, "status", "--porcelain")
	if err != nil {
		return "", false, err
	}
	if strings.TrimSpace(statusOut) == "" {
		sha, err := m.HeadSHA(ctx, workspaceDir)
		return sha, false, err
	}

	if _, err := m.runGit(ctx, nil, "-C", workspaceDir, "add", "-A"); err != nil {
		return "", false, err
	}

	fullMsg := strings.TrimSpace(message)
	if fullMsg == "" {
		fullMsg = "factory: implement approved task"
	}
	fullMsg = fmt.Sprintf("%s\n\nFactory-Task-ID: %s", fullMsg, taskID)

	commitEnv := []string{
		"GIT_AUTHOR_NAME=Engineering Factory",
		"GIT_AUTHOR_EMAIL=factory@local.invalid",
		"GIT_COMMITTER_NAME=Engineering Factory",
		"GIT_COMMITTER_EMAIL=factory@local.invalid",
	}
	if _, err := m.runGit(ctx, commitEnv, "-C", workspaceDir, "commit", "-m", fullMsg); err != nil {
		return "", false, err
	}

	sha, err := m.HeadSHA(ctx, workspaceDir)
	return sha, true, err
}

func (m *Manager) HeadSHA(ctx context.Context, workspaceDir string) (string, error) {
	out, err := m.runGit(ctx, nil, "-C", workspaceDir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// ListChangedFiles returns files modified between baseSHA and HEAD (plus untracked/dirty files).
func (m *Manager) ListChangedFiles(ctx context.Context, workspaceDir, baseSHA string) ([]string, error) {
	out, err := m.runGit(ctx, nil, "-C", workspaceDir, "diff", "--name-only", baseSHA+"..HEAD")
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if f := strings.TrimSpace(line); f != "" {
			files = append(files, f)
		}
	}
	return files, nil
}

// ListCommitsSince returns commit SHAs created on top of baseSHA.
func (m *Manager) ListCommitsSince(ctx context.Context, workspaceDir, baseSHA string) ([]string, error) {
	out, err := m.runGit(ctx, nil, "-C", workspaceDir, "rev-list", "--reverse", baseSHA+"..HEAD")
	if err != nil {
		return nil, err
	}
	commits := []string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if sha := strings.TrimSpace(line); sha != "" {
			commits = append(commits, sha)
		}
	}
	return commits, nil
}

// GetDiff returns the unified diff between baseSHA and HEAD, capped to maxBytes.
func (m *Manager) GetDiff(ctx context.Context, workspaceDir, baseSHA string, maxBytes int) (string, bool, error) {
	out, err := m.runGit(ctx, nil, "-C", workspaceDir, "diff", baseSHA+"..HEAD")
	if err != nil {
		return "", false, err
	}
	if maxBytes > 0 && len(out) > maxBytes {
		return out[:maxBytes] + "\n... [diff truncated]", true, nil
	}
	return out, false, nil
}

// GetDiffStats parses `git diff --numstat` between baseSHA and HEAD.
func (m *Manager) GetDiffStats(ctx context.Context, workspaceDir, baseSHA string) (contracts.DiffStats, error) {
	out, err := m.runGit(ctx, nil, "-C", workspaceDir, "diff", "--numstat", baseSHA+"..HEAD")
	if err != nil {
		return contracts.DiffStats{}, err
	}

	var stats contracts.DiffStats
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		stats.FilesChanged++
		if ins, err := strconv.Atoi(fields[0]); err == nil {
			stats.Insertions += ins
		}
		if del, err := strconv.Atoi(fields[1]); err == nil {
			stats.Deletions += del
		}
	}
	return stats, nil
}

// PushBranch pushes the local task branch directly to remoteURL from the host
// using transient env credentials so credentials never enter sandbox containers.
func (m *Manager) PushBranch(
	ctx context.Context,
	workspaceDir string,
	remoteURL string,
	branchName string,
	token string,
) error {
	env := gitAuthEnv(remoteURL, token)
	refspec := fmt.Sprintf("HEAD:refs/heads/%s", branchName)
	if _, err := m.runGit(ctx, env, "-C", workspaceDir, "push", remoteURL, refspec); err != nil {
		return fmt.Errorf("pushing branch %q: %w", branchName, err)
	}
	return nil
}
