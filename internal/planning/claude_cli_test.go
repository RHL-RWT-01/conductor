package planning

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestClaudeCLIPlannerParsesEnvelopeJSON(t *testing.T) {
	fakeBin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
cat >/dev/null
cat <<'EOF'
{"type":"result","is_error":false,"result":"{\"schema_version\":\"implementation_plan/v1\",\"task_id\":\"task_99\",\"summary\":\"Refactor auth middleware\",\"requirements\":[\"Check expiry\"],\"acceptance_criteria\":[\"Unit tests pass\"],\"affected_files\":[{\"path\":\"auth.go\",\"reason\":\"Validate exp\"}],\"steps\":[{\"id\":\"step-1\",\"title\":\"Add check\",\"details\":\"Check exp claim\",\"depends_on\":[]}],\"verification_plan\":[\"unit-tests\"],\"risks\":[],\"out_of_scope\":[]}","usage":{"input_tokens":800,"output_tokens":200}}
EOF
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}

	planner, err := NewClaudeCLIPlanner(fakeBin)
	if err != nil {
		t.Fatalf("NewClaudeCLIPlanner: %v", err)
	}
	resp, err := planner.GeneratePlan(context.Background(), PlanRequest{
		TaskID:       "task_99",
		RepoFullName: "acme/api",
		Title:        "Validate JWT exp",
	})
	if err != nil {
		t.Fatalf("GeneratePlan: %v", err)
	}
	if resp.Provider != "claude-cli" || resp.InputTokens != 800 || resp.Plan.Summary != "Refactor auth middleware" {
		t.Fatalf("unexpected planner response: %+v", resp)
	}
}
