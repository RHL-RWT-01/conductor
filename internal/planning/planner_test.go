package planning

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestAnthropicPlannerParsesAndValidatesPlan(t *testing.T) {
	var seenKey string
	var seenVersion string

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenKey = r.Header.Get("x-api-key")
		seenVersion = r.Header.Get("anthropic-version")

		_ = json.NewEncoder(w).Encode(map[string]any{
			"model": "claude-sonnet-4-20250514",
			"content": []map[string]string{
				{
					"type": "text",
					"text": "```json\n" + `{
						"schema_version": "implementation_plan/v1",
						"task_id": "task_42",
						"summary": "Add retry backoff for GitHub 5xx responses",
						"requirements": ["Retry 502/503/504 up to 3 times"],
						"acceptance_criteria": ["Unit test verifies 503 recovery"],
						"affected_files": [{"path": "internal/github/client.go", "reason": "Add retry loop"}],
						"steps": [{"id": "step-1", "title": "Add retry loop", "details": "Wrap http call", "depends_on": []}],
						"verification_plan": ["unit-tests"],
						"risks": [],
						"out_of_scope": []
					}` + "\n```",
				},
			},
			"usage": map[string]int64{
				"input_tokens":  1200,
				"output_tokens": 350,
			},
		})
	})

	hc := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, r)
			return rec.Result(), nil
		}),
	}

	planner, err := NewAnthropicPlanner(
		"sk-ant-test",
		WithBaseURL("https://api.anthropic.test"),
		WithHTTPClient(hc),
	)
	if err != nil {
		t.Fatalf("NewAnthropicPlanner: %v", err)
	}

	resp, err := planner.GeneratePlan(context.Background(), PlanRequest{
		TaskID:       "task_42",
		RepoFullName: "acme/factory",
		Title:        "Add GitHub retries",
		Description:  "Retry transient 5xx responses",
	})
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}

	if seenKey != "sk-ant-test" || seenVersion != anthropicAPIVersion {
		t.Fatalf("unexpected auth headers: key=%q version=%q", seenKey, seenVersion)
	}
	if resp.Provider != "anthropic" || resp.InputTokens != 1200 || resp.OutputTokens != 350 {
		t.Fatalf("unexpected response metadata: %+v", resp)
	}
	if resp.Plan.Summary != "Add retry backoff for GitHub 5xx responses" || len(resp.Plan.Steps) != 1 {
		t.Fatalf("unexpected plan: %+v", resp.Plan)
	}
}

func TestHeuristicPlannerProducesValidPlan(t *testing.T) {
	p := NewHeuristicPlanner()
	resp, err := p.GeneratePlan(context.Background(), PlanRequest{
		TaskID:       "task_local",
		RepoFullName: "acme/app",
		Title:        "Fix nil check in client",
		Description:  "Guard against nil response body in internal/github/client.go",
		Profile: contracts.RepoProfile{
			Checks: []contracts.CheckSpec{
				{Kind: "unit-tests", Command: "go test ./...", Configured: true},
				{Kind: "lint", Configured: false},
			},
		},
		Context: repo.RepoContext{
			RelevantFiles: []repo.FileSnippet{
				{Path: "internal/github/client.go", Score: 60, Reasons: []string{"explicit path match"}},
			},
		},
	})
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}
	if err := resp.Plan.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if len(resp.Plan.AffectedFiles) != 1 || resp.Plan.AffectedFiles[0].Path != "internal/github/client.go" {
		t.Fatalf("unexpected affected files: %+v", resp.Plan.AffectedFiles)
	}
	if len(resp.Plan.VerificationPlan) != 1 || resp.Plan.VerificationPlan[0] != "unit-tests" {
		t.Fatalf("unexpected verification plan: %+v", resp.Plan.VerificationPlan)
	}
}
