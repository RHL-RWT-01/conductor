package workflow

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/agent"
	"github.com/rahul-rawat/engineering-factory/internal/artifacts"
	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/planning"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
	"github.com/rahul-rawat/engineering-factory/internal/review"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/verify"
)

type recordingGitHub struct {
	fakeGitHub
	createdPRs []contracts.CreatePRRequest
}

func (g *recordingGitHub) CreateDraftPullRequest(
	_ context.Context,
	req contracts.CreatePRRequest,
) (contracts.GitHubPR, error) {
	g.createdPRs = append(g.createdPRs, req)
	return contracts.GitHubPR{
		Number: 101,
		URL:    "https://github.com/acme/sample/pull/101",
		State:  "open",
		Draft:  true,
	}, nil
}

type flakySandbox struct {
	failUntil int32
	calls     atomic.Int32
}

func (f *flakySandbox) Bootstrap(_ context.Context, _ contracts.SandboxConfig, _ []string) (contracts.ExecOutput, error) {
	return contracts.ExecOutput{ExitCode: 0, Stdout: "ok", DurationMS: 5}, nil
}

func (f *flakySandbox) RunCommand(_ context.Context, _ contracts.SandboxConfig, cmd contracts.CommandSpec) (contracts.ExecOutput, error) {
	if cmd.Name == "unit-tests" {
		n := f.calls.Add(1)
		if n <= f.failUntil {
			return contracts.ExecOutput{ExitCode: 1, Stderr: "FAIL TestGreeting: expected hello", DurationMS: 10}, nil
		}
	}
	return contracts.ExecOutput{ExitCode: 0, Stdout: "ok", DurationMS: 10}, nil
}

type blockingReviewer struct{}

func (blockingReviewer) Name() string { return "blocking-test" }

func (blockingReviewer) Review(_ context.Context, _ review.ReviewRequest) (review.ReviewResponse, error) {
	return review.ReviewResponse{
		Provider: "blocking-test",
		Model:    "test",
		Report: contracts.ReviewReport{
			SchemaVersion:        contracts.SchemaReviewReportV1,
			Verdict:              "block",
			Summary:              "Security issue detected in diff",
			RequirementsCoverage: []contracts.RequirementCoverage{},
			Findings: []contracts.ReviewFinding{
				{Severity: "high", File: "main.go", Message: "Hardcoded secret"},
			},
			Risks:              []string{"credential exposure"},
			RecommendedPRTitle: "Blocked",
		},
	}, nil
}

func TestFullPipelineBoundedRepairAndDraftPR(t *testing.T) {
	ctx := context.Background()
	originDir := createFixtureGoRepo(t)
	memStore := store.NewMemoryStore()
	repoMgr, _ := repo.NewManager(t.TempDir())
	artStore, _ := artifacts.NewLocalStore(t.TempDir())

	proj, _ := memStore.EnsureDefaultProject(ctx)
	registered, _ := memStore.UpsertRepository(ctx, domain.Repository{
		ProjectID:        proj.ID,
		Owner:            "acme",
		Name:             "sample",
		FullName:         "acme/sample",
		CloneURL:         originDir,
		DefaultBranch:    "main",
		OnboardingStatus: domain.OnboardingCompleted,
	})

	task, _ := memStore.CreateTask(ctx, domain.Task{
		RepositoryID:      registered.ID,
		Title:             "Print greeting in main.go",
		Description:       "Print hello world on startup",
		Status:            domain.TaskQueued,
		MaxRepairAttempts: 2,
	})

	gh := &recordingGitHub{fakeGitHub: fakeGitHub{cloneURL: originDir}}
	sb := &flakySandbox{failUntil: 1} // Fail first verification, pass after 1 repair!

	var agentCalls atomic.Int32
	stubAg := agent.NewStubAgent(func(_ context.Context, a contracts.TaskAssignment) (contracts.AgentResult, error) {
		n := agentCalls.Add(1)
		code := "package main\nfunc main() { println(\"attempt\") }\n"
		if a.Mode == "repair" {
			if a.RepairContext == nil || !strings.Contains(a.RepairContext.FailureSummary, "TestGreeting") {
				t.Errorf("expected failure diagnostics in repair context, got %+v", a.RepairContext)
			}
			code = "package main\nfunc main() { println(\"hello\") }\n"
		}
		_ = os.WriteFile(filepath.Join(a.WorkspacePath, "main.go"), []byte(code), 0o644)
		return contracts.AgentResult{
			SchemaVersion: contracts.SchemaAgentResultV1,
			Provider:      "stub",
			Model:         "stub-v1",
			Status:        "completed",
			Summary:       "edited main.go",
			ChangedFiles:  []string{"main.go"},
			Commits:       []string{},
			Usage:         contracts.AgentUsage{InputTokens: 500 * int64(n), OutputTokens: 100, EstimatedCostUSD: 0.02},
		}, nil
	})

	eng := engine.New(memStore)
	handler := &TaskPipelineHandler{
		Store:     memStore,
		GitHub:    gh,
		RepoMgr:   repoMgr,
		Artifacts: artStore,
		Planner:   planning.NewHeuristicPlanner(),
		Agent:     stubAg,
		Verifier:  verify.NewRunner(sb, artStore),
		Reviewer:  review.NewHeuristicReviewer(),
		SkipPush:  true,
	}
	handler.Register(eng)

	run, _ := eng.Enqueue(ctx, KindTaskPipeline, TaskPipelineInput{TaskID: task.ID}, engine.EnqueueOptions{
		RepositoryID: registered.ID,
		TaskID:       task.ID,
	})
	_ = memStore.AttachTaskWorkflowRun(ctx, task.ID, run.ID)

	// 1. Run until waiting for human plan approval.
	_, _ = eng.ProcessOnce(ctx)
	sigBytes, _ := json.Marshal(domain.PlanDecision{Approved: true, Reviewer: "rahul"})
	_ = memStore.SendWorkflowSignal(ctx, run.ID, SignalPlanDecision, sigBytes)

	// 2. Resume -> implement -> verify(fail) -> repair -> verify(pass) -> review -> Draft PR!
	_, _ = eng.ProcessOnce(ctx)

	finalTask, _ := memStore.GetTask(ctx, task.ID)
	if finalTask.Status != domain.TaskPRCreated {
		finalRun, _ := memStore.GetWorkflowRun(ctx, run.ID)
		t.Fatalf("final task status = %q, want pr_created (run err=%q)", finalTask.Status, finalRun.ErrorMessage)
	}
	if finalTask.RepairAttempts != 1 {
		t.Fatalf("repair_attempts = %d, want 1", finalTask.RepairAttempts)
	}
	if agentCalls.Load() != 2 {
		t.Fatalf("agent called %d times, want 2 (1 implement + 1 repair)", agentCalls.Load())
	}
	if len(gh.createdPRs) != 1 || !strings.Contains(gh.createdPRs[0].Body, "Verification Evidence") {
		t.Fatalf("expected 1 evidence-backed draft PR, got %+v", gh.createdPRs)
	}

	prRec, err := memStore.GetPullRequestByTask(ctx, task.ID)
	if err != nil || !prRec.Draft || prRec.PRNumber != 101 {
		t.Fatalf("persisted PR = (%+v, %v)", prRec, err)
	}
}

func TestPipelineExhaustedRepairsAndReviewBlockEscalateToHuman(t *testing.T) {
	t.Run("exhausted repairs stop safely at needs_human", func(t *testing.T) {
		ctx := context.Background()
		originDir := createFixtureGoRepo(t)
		memStore := store.NewMemoryStore()
		repoMgr, _ := repo.NewManager(t.TempDir())
		artStore, _ := artifacts.NewLocalStore(t.TempDir())

		proj, _ := memStore.EnsureDefaultProject(ctx)
		registered, _ := memStore.UpsertRepository(ctx, domain.Repository{
			ProjectID: proj.ID, Owner: "acme", Name: "sample", FullName: "acme/sample",
			CloneURL: originDir, DefaultBranch: "main", OnboardingStatus: domain.OnboardingCompleted,
		})
		task, _ := memStore.CreateTask(ctx, domain.Task{
			RepositoryID: registered.ID, Title: "Broken change", Status: domain.TaskQueued, MaxRepairAttempts: 2,
		})

		gh := &recordingGitHub{fakeGitHub: fakeGitHub{cloneURL: originDir}}
		sb := &flakySandbox{failUntil: 99} // Always fails verification!

		eng := engine.New(memStore)
		handler := &TaskPipelineHandler{
			Store: memStore, GitHub: gh, RepoMgr: repoMgr, Artifacts: artStore,
			Planner: planning.NewHeuristicPlanner(), Agent: agent.NewStubAgent(nil),
			Verifier: verify.NewRunner(sb, artStore), Reviewer: review.NewHeuristicReviewer(), SkipPush: true,
		}
		handler.Register(eng)

		run, _ := eng.Enqueue(ctx, KindTaskPipeline, TaskPipelineInput{TaskID: task.ID}, engine.EnqueueOptions{TaskID: task.ID})
		_, _ = eng.ProcessOnce(ctx)
		sig, _ := json.Marshal(domain.PlanDecision{Approved: true})
		_ = memStore.SendWorkflowSignal(ctx, run.ID, SignalPlanDecision, sig)
		_, _ = eng.ProcessOnce(ctx)

		finalTask, _ := memStore.GetTask(ctx, task.ID)
		if finalTask.Status != domain.TaskNeedsHuman {
			t.Fatalf("status = %q, want needs_human", finalTask.Status)
		}
		if finalTask.RepairAttempts != 2 {
			t.Fatalf("repair_attempts = %d, want 2", finalTask.RepairAttempts)
		}
		if len(gh.createdPRs) != 0 {
			t.Fatalf("expected 0 PRs on failed verification, got %d", len(gh.createdPRs))
		}
	})

	t.Run("blocked independent review stops before PR creation", func(t *testing.T) {
		ctx := context.Background()
		originDir := createFixtureGoRepo(t)
		memStore := store.NewMemoryStore()
		repoMgr, _ := repo.NewManager(t.TempDir())
		artStore, _ := artifacts.NewLocalStore(t.TempDir())

		proj, _ := memStore.EnsureDefaultProject(ctx)
		registered, _ := memStore.UpsertRepository(ctx, domain.Repository{
			ProjectID: proj.ID, Owner: "acme", Name: "sample", FullName: "acme/sample",
			CloneURL: originDir, DefaultBranch: "main", OnboardingStatus: domain.OnboardingCompleted,
		})
		task, _ := memStore.CreateTask(ctx, domain.Task{
			RepositoryID: registered.ID, Title: "Risky change", Status: domain.TaskQueued, MaxRepairAttempts: 1,
		})

		gh := &recordingGitHub{fakeGitHub: fakeGitHub{cloneURL: originDir}}
		eng := engine.New(memStore)
		handler := &TaskPipelineHandler{
			Store: memStore, GitHub: gh, RepoMgr: repoMgr, Artifacts: artStore,
			Planner: planning.NewHeuristicPlanner(), Agent: agent.NewStubAgent(nil),
			Verifier: verify.NewRunner(passingSandbox{}, artStore), Reviewer: blockingReviewer{}, SkipPush: true,
		}
		handler.Register(eng)

		run, _ := eng.Enqueue(ctx, KindTaskPipeline, TaskPipelineInput{TaskID: task.ID}, engine.EnqueueOptions{TaskID: task.ID})
		_, _ = eng.ProcessOnce(ctx)
		sig, _ := json.Marshal(domain.PlanDecision{Approved: true})
		_ = memStore.SendWorkflowSignal(ctx, run.ID, SignalPlanDecision, sig)
		_, _ = eng.ProcessOnce(ctx)

		finalTask, _ := memStore.GetTask(ctx, task.ID)
		if finalTask.Status != domain.TaskNeedsHuman {
			t.Fatalf("status = %q, want needs_human", finalTask.Status)
		}
		if len(gh.createdPRs) != 0 {
			t.Fatalf("expected 0 PRs when review blocks, got %d", len(gh.createdPRs))
		}
	})
}
