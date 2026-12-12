package review

import (
	"context"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

type fakeReviewAgent struct {
	gotAssignment contracts.TaskAssignment
	response      contracts.AgentResult
}

func (f *fakeReviewAgent) Name() string { return "fake-harness" }
func (f *fakeReviewAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{SupportsReadOnlyMode: true}
}
func (f *fakeReviewAgent) Inspect(_ context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	f.gotAssignment = assignment
	return f.response, nil
}
func (f *fakeReviewAgent) Execute(_ context.Context, _ contracts.TaskAssignment) (contracts.AgentResult, error) {
	panic("HarnessReviewer must never call Execute")
}

func TestHarnessReviewerUsesFreshReadOnlySession(t *testing.T) {
	fake := &fakeReviewAgent{
		response: contracts.AgentResult{
			SchemaVersion: contracts.SchemaAgentResultV1,
			Provider:      "claude-code-local",
			Model:         "claude-sonnet-4-20250514",
			Status:        "completed",
			Summary: `{
  "schema_version": "review_report/v1",
  "verdict": "approve",
  "summary": "Clean, scoped implementation with passing tests.",
  "requirements_coverage": [{"requirement": "Retry 503", "status": "met", "evidence": "client.go"}],
  "findings": [],
  "risks": [],
  "recommended_pr_title": "Add bounded retry backoff to HTTP client"
}`,
			Usage: contracts.AgentUsage{InputTokens: 800, OutputTokens: 200},
		},
	}

	r, err := NewHarnessReviewer(fake)
	if err != nil {
		t.Fatalf("NewHarnessReviewer: %v", err)
	}

	resp, err := r.Review(context.Background(), ReviewRequest{
		TaskID:           "task_42",
		WorkflowRunID:    "wfr_99",
		RepoFullName:     "acme/api",
		Title:            "Add retry backoff",
		WorkspacePath:    "/tmp/ws-review",
		ProviderOverride: "claude-cli",
		ModelOverride:    "claude-sonnet-4-20250514",
		Diff:             "diff --git a/client.go b/client.go",
		ChangedFiles:     []string{"client.go"},
	})
	if err != nil {
		t.Fatalf("Review: %v", err)
	}

	if fake.gotAssignment.Mode != "inspect" {
		t.Fatalf("mode = %q, want inspect", fake.gotAssignment.Mode)
	}
	if fake.gotAssignment.ResumeSessionID != "" {
		t.Fatalf("reviewer must never resume implementer session, got %q", fake.gotAssignment.ResumeSessionID)
	}
	if fake.gotAssignment.WorkspacePath != "/tmp/ws-review" {
		t.Fatalf("workspace = %q, want /tmp/ws-review", fake.gotAssignment.WorkspacePath)
	}
	if resp.Report.Verdict != "approve" {
		t.Fatalf("verdict = %q, want approve", resp.Report.Verdict)
	}
}
