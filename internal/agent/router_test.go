package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

func TestRouterAgentDispatchesToCodexAndGeminiWithLiveLogs(t *testing.T) {
	ws := t.TempDir()

	codexScript := filepath.Join(ws, "fake-codex.sh")
	if err := os.WriteFile(codexScript, []byte("#!/bin/sh\necho 'codex line 1'\necho 'codex done'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	geminiScript := filepath.Join(ws, "fake-gemini.sh")
	if err := os.WriteFile(geminiScript, []byte("#!/bin/sh\necho 'gemini line 1'\necho 'gemini done'\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	codexAg, err := NewCodexLocalAgent(codexScript, "o4-mini", nil)
	if err != nil {
		t.Fatalf("NewCodexLocalAgent: %v", err)
	}
	geminiAg, err := NewGeminiLocalAgent(geminiScript, "gemini-2.5-pro", nil)
	if err != nil {
		t.Fatalf("NewGeminiLocalAgent: %v", err)
	}

	router := NewRouterAgent(NewStubAgent(nil), map[string]contracts.Agent{
		"codex-cli":  codexAg,
		"gemini-cli": geminiAg,
	})

	var mu sync.Mutex
	var streamed []string
	sink := func(stream, level, line string) {
		mu.Lock()
		streamed = append(streamed, stream+":"+level+":"+line)
		mu.Unlock()
	}

	baseAssign := contracts.TaskAssignment{
		SchemaVersion: contracts.SchemaTaskAssignmentV1,
		TaskID:        "task_route_1",
		WorkflowRunID: "wfr_route_1",
		Mode:          "implement",
		Attempt:       1,
		WorkspacePath: ws,
		BaseSHA:       "abc123",
		BranchName:    "factory/test",
		Plan: contracts.ImplementationPlan{
			SchemaVersion: contracts.SchemaImplementationPlanV1,
			TaskID:        "task_route_1",
			Summary:       "Test routing",
			Steps:         []contracts.PlanStep{{ID: "s1", Title: "Do work"}},
		},
		LogSink: sink,
	}

	// Route to codex-cli with model override
	codexAssign := baseAssign
	codexAssign.ProviderOverride = "codex-cli"
	codexAssign.ModelOverride = "gpt-5-codex"
	res, err := router.Execute(context.Background(), codexAssign)
	if err != nil {
		t.Fatalf("codex Execute: %v", err)
	}
	if res.Provider != "codex-cli" || res.Model != "gpt-5-codex" || res.Status != "completed" {
		t.Fatalf("unexpected codex result: %+v", res)
	}

	// Route to gemini-cli
	geminiAssign := baseAssign
	geminiAssign.ProviderOverride = "gemini-cli"
	res, err = router.Execute(context.Background(), geminiAssign)
	if err != nil {
		t.Fatalf("gemini Execute: %v", err)
	}
	if res.Provider != "gemini-cli" || res.Model != "gemini-2.5-pro" || res.Status != "completed" {
		t.Fatalf("unexpected gemini result: %+v", res)
	}

	mu.Lock()
	joined := strings.Join(streamed, "|")
	mu.Unlock()
	if !strings.Contains(joined, "agent:stdout:codex line 1") || !strings.Contains(joined, "agent:stdout:gemini done") {
		t.Fatalf("expected live streamed log lines, got %q", joined)
	}
}
