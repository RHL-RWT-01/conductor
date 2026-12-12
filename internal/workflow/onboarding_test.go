package workflow

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/artifacts"
	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/verify"
)

type fakeGitHub struct {
	cloneURL string
}

func (f *fakeGitHub) GetRepository(_ context.Context, owner, name string) (contracts.GitHubRepo, error) {
	return contracts.GitHubRepo{
		Owner:         owner,
		Name:          name,
		FullName:      owner + "/" + name,
		CloneURL:      f.cloneURL,
		DefaultBranch: "main",
	}, nil
}

func (f *fakeGitHub) GetIssue(_ context.Context, _, _ string, _ int) (contracts.GitHubIssue, error) {
	return contracts.GitHubIssue{}, nil
}

func (f *fakeGitHub) ListIssues(_ context.Context, _, _ string, _ contracts.IssueFilter) ([]contracts.GitHubIssue, error) {
	return []contracts.GitHubIssue{}, nil
}

func (f *fakeGitHub) CreateDraftPullRequest(_ context.Context, _ contracts.CreatePRRequest) (contracts.GitHubPR, error) {
	return contracts.GitHubPR{}, nil
}

func (f *fakeGitHub) CreateIssueComment(_ context.Context, _, _ string, _ int, _ string) error {
	return nil
}

func (f *fakeGitHub) CreateCheckRun(_ context.Context, _ contracts.CheckRunRequest) (contracts.GitHubCheckRun, error) {
	return contracts.GitHubCheckRun{ID: 1, Status: "completed"}, nil
}

func (f *fakeGitHub) GetCloneToken(_ context.Context, _, _ string) (string, error) {
	return "", nil
}

type passingSandbox struct{}

func (passingSandbox) Bootstrap(_ context.Context, _ contracts.SandboxConfig, _ []string) (contracts.ExecOutput, error) {
	return contracts.ExecOutput{ExitCode: 0, Stdout: "bootstrapped", DurationMS: 10}, nil
}

func (passingSandbox) RunCommand(_ context.Context, _ contracts.SandboxConfig, _ contracts.CommandSpec) (contracts.ExecOutput, error) {
	return contracts.ExecOutput{ExitCode: 0, Stdout: "ok", DurationMS: 20}, nil
}

func TestOnboardRepositoryWorkflowEndToEnd(t *testing.T) {
	ctx := context.Background()
	originDir := createFixtureGoRepo(t)
	memStore := store.NewMemoryStore()
	repoMgr, err := repo.NewManager(t.TempDir())
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	artStore, err := artifacts.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	eng := engine.New(memStore)
	handler := &OnboardingHandler{
		Store:    memStore,
		GitHub:   &fakeGitHub{cloneURL: originDir},
		RepoMgr:  repoMgr,
		Verifier: verify.NewRunner(passingSandbox{}, artStore),
	}
	handler.Register(eng)

	run, err := eng.Enqueue(ctx, KindRepoOnboarding, OnboardRepositoryInput{
		Owner: "acme",
		Name:  "sample",
	}, engine.EnqueueOptions{})
	if err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	processed, err := eng.ProcessOnce(ctx)
	if err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v)", processed, err)
	}

	completedRun, err := memStore.GetWorkflowRun(ctx, run.ID)
	if err != nil {
		t.Fatalf("GetWorkflowRun: %v", err)
	}
	if completedRun.Status != domain.WorkflowCompleted {
		t.Fatalf("workflow status = %q, want completed (err=%q)", completedRun.Status, completedRun.ErrorMessage)
	}

	var result OnboardRepositoryResult
	if err := json.Unmarshal(completedRun.OutputJSON, &result); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
	if result.OnboardingStatus != domain.OnboardingCompleted {
		t.Fatalf("onboarding_status = %q, want completed", result.OnboardingStatus)
	}
	if result.BaselineStatus != domain.BaselinePassed {
		t.Fatalf("baseline_status = %q, want passed", result.BaselineStatus)
	}

	steps, err := memStore.ListWorkflowSteps(ctx, run.ID)
	if err != nil {
		t.Fatalf("ListWorkflowSteps: %v", err)
	}
	if len(steps) != 5 {
		t.Fatalf("recorded %d steps, want 5", len(steps))
	}

	persisted, err := memStore.GetRepositoryBySlug(ctx, "acme/sample")
	if err != nil {
		t.Fatalf("GetRepositoryBySlug: %v", err)
	}
	if persisted.OnboardingStatus != domain.OnboardingCompleted || persisted.BaselineStatus != domain.BaselinePassed {
		t.Fatalf("unexpected persisted repo state: %+v", persisted)
	}

	vrun, err := memStore.GetLatestVerificationRun(ctx, persisted.ID, "baseline")
	if err != nil {
		t.Fatalf("GetLatestVerificationRun: %v", err)
	}
	if vrun.Status != contracts.VerificationStatusPassed {
		t.Fatalf("verification run status = %q, want passed", vrun.Status)
	}
}

func createFixtureGoRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	run := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v (%s)", args, err, string(out))
		}
	}

	run("init", "-b", "main")
	write("go.mod", "module example.com/sample\n\ngo 1.24\n")
	write("main.go", "package main\nfunc main() {}\n")
	run("add", ".")
	run("commit", "-m", "init")
	return dir
}
