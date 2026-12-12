package workflow

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/planning"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

type countingPlanner struct {
	inner planning.Planner
	calls atomic.Int32
}

func (c *countingPlanner) Name() string { return c.inner.Name() }

func (c *countingPlanner) GeneratePlan(ctx context.Context, req planning.PlanRequest) (planning.PlanResponse, error) {
	c.calls.Add(1)
	return c.inner.GeneratePlan(ctx, req)
}

func TestTaskPlanningWorkflowApproveAndReject(t *testing.T) {
	tests := []struct {
		name           string
		approved       bool
		wantTaskStatus domain.TaskStatus
		wantPlanStatus domain.PlanStatus
	}{
		{
			name:           "human approves plan",
			approved:       true,
			wantTaskStatus: domain.TaskImplementing,
			wantPlanStatus: domain.PlanApproved,
		},
		{
			name:           "human rejects plan",
			approved:       false,
			wantTaskStatus: domain.TaskRejected,
			wantPlanStatus: domain.PlanRejected,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			originDir := createFixtureGoRepo(t)
			memStore := store.NewMemoryStore()
			repoMgr, err := repo.NewManager(t.TempDir())
			if err != nil {
				t.Fatalf("NewManager: %v", err)
			}

			proj, _ := memStore.EnsureDefaultProject(ctx)
			registered, err := memStore.UpsertRepository(ctx, domain.Repository{
				ProjectID:        proj.ID,
				Owner:            "acme",
				Name:             "sample",
				FullName:         "acme/sample",
				CloneURL:         originDir,
				DefaultBranch:    "main",
				OnboardingStatus: domain.OnboardingCompleted,
			})
			if err != nil {
				t.Fatalf("UpsertRepository: %v", err)
			}

			task, err := memStore.CreateTask(ctx, domain.Task{
				RepositoryID: registered.ID,
				Title:        "Update main.go greeting",
				Description:  "Print startup version banner in main.go",
				Status:       domain.TaskQueued,
			})
			if err != nil {
				t.Fatalf("CreateTask: %v", err)
			}

			planner := &countingPlanner{inner: planning.NewHeuristicPlanner()}
			eng := engine.New(memStore)
			handler := &TaskPipelineHandler{
				Store:   memStore,
				GitHub:  &fakeGitHub{cloneURL: originDir},
				RepoMgr: repoMgr,
				Planner: planner,
			}
			handler.Register(eng)

			run, err := eng.Enqueue(ctx, KindTaskPipeline, TaskPipelineInput{
				TaskID: task.ID,
			}, engine.EnqueueOptions{
				RepositoryID: registered.ID,
				TaskID:       task.ID,
			})
			if err != nil {
				t.Fatalf("Enqueue: %v", err)
			}
			_ = memStore.AttachTaskWorkflowRun(ctx, task.ID, run.ID)

			// Step 1: Run until durable pause awaiting human approval.
			processed, err := eng.ProcessOnce(ctx)
			if err != nil || !processed {
				t.Fatalf("ProcessOnce #1 = (%v, %v)", processed, err)
			}

			pausedRun, _ := memStore.GetWorkflowRun(ctx, run.ID)
			if pausedRun.Status != domain.WorkflowWaitingSignal {
				t.Fatalf("workflow status = %q, want waiting_signal (err=%q)", pausedRun.Status, pausedRun.ErrorMessage)
			}
			pausedTask, _ := memStore.GetTask(ctx, task.ID)
			if pausedTask.Status != domain.TaskAwaitingPlanApproval {
				t.Fatalf("task status = %q, want awaiting_plan_approval", pausedTask.Status)
			}
			planRec, err := memStore.GetLatestImplementationPlan(ctx, task.ID)
			if err != nil {
				t.Fatalf("GetLatestImplementationPlan: %v", err)
			}
			if planRec.Plan.SchemaVersion != contracts.SchemaImplementationPlanV1 {
				t.Fatalf("plan schema_version = %q", planRec.Plan.SchemaVersion)
			}

			// Step 2: Deliver human approval/rejection signal and resume.
			sigBytes, _ := json.Marshal(domain.PlanDecision{
				Approved: tc.approved,
				Reviewer: "rahul",
				Comment:  "reviewed",
			})
			if err := memStore.SendWorkflowSignal(ctx, run.ID, SignalPlanDecision, sigBytes); err != nil {
				t.Fatalf("SendWorkflowSignal: %v", err)
			}

			processed, err = eng.ProcessOnce(ctx)
			if err != nil || !processed {
				t.Fatalf("ProcessOnce #2 = (%v, %v)", processed, err)
			}

			doneRun, _ := memStore.GetWorkflowRun(ctx, run.ID)
			if doneRun.Status != domain.WorkflowCompleted {
				t.Fatalf("final workflow status = %q, want completed (err=%q)", doneRun.Status, doneRun.ErrorMessage)
			}

			doneTask, _ := memStore.GetTask(ctx, task.ID)
			if doneTask.Status != tc.wantTaskStatus {
				t.Fatalf("final task status = %q, want %q", doneTask.Status, tc.wantTaskStatus)
			}

			donePlan, _ := memStore.GetLatestImplementationPlan(ctx, task.ID)
			if donePlan.Status != tc.wantPlanStatus {
				t.Fatalf("final plan status = %q, want %q", donePlan.Status, tc.wantPlanStatus)
			}

			// Planner MUST have executed only once (replayed from checkpoint on resume!).
			if planner.calls.Load() != 1 {
				t.Fatalf("planner called %d times, want 1", planner.calls.Load())
			}
		})
	}
}
