package planning

import (
	"context"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

type fakeInspectAgent struct {
	gotAssignment contracts.TaskAssignment
	response      contracts.AgentResult
}

func (f *fakeInspectAgent) Name() string { return "fake-harness" }
func (f *fakeInspectAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{SupportsReadOnlyMode: true}
}
func (f *fakeInspectAgent) Inspect(_ context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	f.gotAssignment = assignment
	return f.response, nil
}
func (f *fakeInspectAgent) Execute(_ context.Context, _ contracts.TaskAssignment) (contracts.AgentResult, error) {
	panic("HarnessPlanner must never call Execute")
}

func TestHarnessPlannerUsesReadOnlyInspectInWorkspace(t *testing.T) {
	fake := &fakeInspectAgent{
		response: contracts.AgentResult{
			SchemaVersion: contracts.SchemaAgentResultV1,
			Provider:      "codex-cli",
			Model:         "o3",
			Status:        "completed",
			Summary: "```json\n" + `{
  "schema_version": "implementation_plan/v1",
  "task_id": "task_42",
  "summary": "Add retry backoff to HTTP client",
  "requirements": ["Retry 502/503 responses"],
  "acceptance_criteria": ["Unit tests cover transient 503"],
  "affected_files": [{"path": "client.go", "reason": "Add retry loop"}],
  "steps": [{"id": "step-1", "title": "Implement backoff", "details": "Use bounded exponential backoff", "depends_on": []}],
  "verification_plan": ["unit-tests"],
  "risks": ["Timeout increase"],
  "out_of_scope": ["Auth refactor"]
}` + "\n```",
			Usage: contracts.AgentUsage{InputTokens: 500, OutputTokens: 150},
		},
	}

	p, err := NewHarnessPlanner(fake)
	if err != nil {
		t.Fatalf("NewHarnessPlanner: %v", err)
	}

	resp, err := p.GeneratePlan(context.Background(), PlanRequest{
		TaskID:           "task_42",
		WorkflowRunID:    "wfr_99",
		RepoFullName:     "acme/api",
		Title:            "Add retry backoff",
		Description:      "Retry 502/503 with exponential backoff",
		WorkspacePath:    "/tmp/ws-test",
		ProviderOverride: "codex-cli",
		ModelOverride:    "o3",
	})
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}

	if fake.gotAssignment.Mode != "inspect" {
		t.Fatalf("mode = %q, want inspect", fake.gotAssignment.Mode)
	}
	if fake.gotAssignment.WorkspacePath != "/tmp/ws-test" {
		t.Fatalf("workspace = %q, want /tmp/ws-test", fake.gotAssignment.WorkspacePath)
	}
	if fake.gotAssignment.ProviderOverride != "codex-cli" || fake.gotAssignment.ModelOverride != "o3" {
		t.Fatalf("overrides not forwarded: %+v", fake.gotAssignment)
	}
	if resp.Provider != "codex-cli" || resp.Model != "o3" {
		t.Fatalf("provider/model = (%q, %q)", resp.Provider, resp.Model)
	}
	if resp.Plan.Summary != "Add retry backoff to HTTP client" || len(resp.Plan.Steps) != 1 {
		t.Fatalf("unexpected plan: %+v", resp.Plan)
	}
}
