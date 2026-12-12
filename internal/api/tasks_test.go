package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

func TestTaskCreatePlanInspectAndApproveEndpoints(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	eng := engine.New(mem)
	srv := NewServer(mem, eng, nil)

	proj, _ := mem.EnsureDefaultProject(ctx)
	_, err := mem.UpsertRepository(ctx, domain.Repository{
		ProjectID:        proj.ID,
		Owner:            "acme",
		Name:             "widget",
		FullName:         "acme/widget",
		CloneURL:         "https://github.com/acme/widget.git",
		DefaultBranch:    "main",
		OnboardingStatus: domain.OnboardingCompleted,
	})
	if err != nil {
		t.Fatalf("UpsertRepository: %v", err)
	}

	// 1. Create a task via POST /api/v1/tasks
	createReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/tasks",
		bytes.NewBufferString(`{"repo":"acme/widget","title":"Add retry logic","description":"Handle 503"}`),
	)
	createRec := httptest.NewRecorder()
	srv.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusAccepted {
		t.Fatalf("create task status = %d, want 202 (%s)", createRec.Code, createRec.Body.String())
	}

	var created struct {
		Task          domain.Task `json:"task"`
		WorkflowRunID string      `json:"workflow_run_id"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	if created.Task.ID == "" || created.WorkflowRunID == "" {
		t.Fatalf("unexpected create response: %+v", created)
	}

	// 2. Approving before task is awaiting_plan_approval must return 409 Conflict.
	earlyApprove := httptest.NewRequest(http.MethodPost, "/api/v1/tasks/"+created.Task.ID+"/approve", nil)
	earlyRec := httptest.NewRecorder()
	srv.ServeHTTP(earlyRec, earlyApprove)
	if earlyRec.Code != http.StatusConflict {
		t.Fatalf("early approve status = %d, want 409", earlyRec.Code)
	}

	// 3. Simulate planner reaching awaiting_plan_approval with a stored plan.
	_, _ = mem.UpdateTaskStatus(ctx, created.Task.ID, domain.TaskAnalyzing)
	_, _ = mem.UpdateTaskStatus(ctx, created.Task.ID, domain.TaskAwaitingPlanApproval)
	_, _ = mem.CreateImplementationPlan(ctx, domain.ImplementationPlanRecord{
		TaskID:        created.Task.ID,
		WorkflowRunID: created.WorkflowRunID,
		Status:        domain.PlanPendingApproval,
		Provider:      "heuristic",
		Model:         "deterministic-v1",
		Plan: contracts.ImplementationPlan{
			SchemaVersion: contracts.SchemaImplementationPlanV1,
			TaskID:        created.Task.ID,
			Summary:       "Add retry logic",
			Steps:         []contracts.PlanStep{{ID: "step-1", Title: "Implement", Details: "Do it", DependsOn: []string{}}},
		},
	})

	// 4. GET /api/v1/tasks/{id}/plan returns the machine-readable plan.
	planReq := httptest.NewRequest(http.MethodGet, "/api/v1/tasks/"+created.Task.ID+"/plan", nil)
	planRec := httptest.NewRecorder()
	srv.ServeHTTP(planRec, planReq)
	if planRec.Code != http.StatusOK {
		t.Fatalf("get plan status = %d (%s)", planRec.Code, planRec.Body.String())
	}

	// 5. POST /api/v1/tasks/{id}/approve delivers the durable signal.
	approveReq := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/tasks/"+created.Task.ID+"/approve",
		bytes.NewBufferString(`{"reviewer":"rahul","comment":"ship it"}`),
	)
	approveRec := httptest.NewRecorder()
	srv.ServeHTTP(approveRec, approveReq)
	if approveRec.Code != http.StatusAccepted {
		t.Fatalf("approve status = %d, want 202 (%s)", approveRec.Code, approveRec.Body.String())
	}
}
