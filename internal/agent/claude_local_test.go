package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/artifacts"
	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

func TestLocalClaudeCodeAgentExecutesBinaryInWorkspace(t *testing.T) {
	wsDir := t.TempDir()
	artStore, err := artifacts.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	// Create a tiny fake `claude` executable that edits a file in cwd and prints Claude JSON output.
	fakeBin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
cat >/dev/null
printf 'edited by claude\n' > hello.txt
printf '{"type":"result","is_error":false,"result":"Updated hello.txt cleanly","total_cost_usd":0.042,"usage":{"input_tokens":3200,"output_tokens":450}}\n'
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}

	ag, err := NewLocalClaudeCodeAgent(artStore, WithLocalClaudeBinary(fakeBin))
	if err != nil {
		t.Fatalf("NewLocalClaudeCodeAgent: %v", err)
	}

	res, err := ag.Execute(context.Background(), contracts.TaskAssignment{
		SchemaVersion: contracts.SchemaTaskAssignmentV1,
		TaskID:        "task_local_1",
		WorkflowRunID: "wfr_local_1",
		Mode:          "implement",
		Attempt:       1,
		WorkspacePath: wsDir,
		Plan: contracts.ImplementationPlan{
			SchemaVersion: contracts.SchemaImplementationPlanV1,
			TaskID:        "task_local_1",
			Summary:       "Create hello.txt",
			Steps:         []contracts.PlanStep{{ID: "step-1", Title: "Write file", Details: "Write hello.txt", DependsOn: []string{}}},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if err := res.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if res.Status != "completed" || res.Summary != "Updated hello.txt cleanly" {
		t.Fatalf("unexpected agent result: %+v", res)
	}
	if res.Usage.InputTokens != 3200 || res.Usage.EstimatedCostUSD != 0.042 {
		t.Fatalf("unexpected usage: %+v", res.Usage)
	}
	if _, err := os.Stat(filepath.Join(wsDir, "hello.txt")); err != nil {
		t.Fatalf("expected claude CLI to run inside workspace dir and create hello.txt: %v", err)
	}
}
