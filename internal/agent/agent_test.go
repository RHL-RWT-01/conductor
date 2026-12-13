package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/artifacts"
	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

type recordingSandbox struct {
	lastCfg contracts.SandboxConfig
	lastCmd contracts.CommandSpec
	out     contracts.ExecOutput
}

func (r *recordingSandbox) Bootstrap(_ context.Context, _ contracts.SandboxConfig, _ []string) (contracts.ExecOutput, error) {
	return contracts.ExecOutput{}, nil
}

func (r *recordingSandbox) RunCommand(
	_ context.Context,
	cfg contracts.SandboxConfig,
	cmd contracts.CommandSpec,
) (contracts.ExecOutput, error) {
	r.lastCfg = cfg
	r.lastCmd = cmd
	return r.out, nil
}

func TestClaudeCodeAgentParsesJSONAndRoutesThroughEgressProxy(t *testing.T) {
	artStore, err := artifacts.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	sb := &recordingSandbox{
		out: contracts.ExecOutput{
			ExitCode:   0,
			DurationMS: 4200,
			Stdout: `{
				"is_error": false,
				"result": "Implemented retry transport and unit tests",
				"total_cost_usd": 0.085,
				"usage": {"input_tokens": 9000, "output_tokens": 1200}
			}`,
		},
	}

	ag := NewClaudeCodeAgent(
		sb,
		artStore,
		WithSandboxImage("factory-sandbox-go:latest"),
		WithEgressProxyURL("http://127.0.0.1:49999"),
	)

	res, err := ag.Execute(context.Background(), contracts.TaskAssignment{
		SchemaVersion: contracts.SchemaTaskAssignmentV1,
		TaskID:        "task_1",
		WorkflowRunID: "wfr_1",
		Mode:          "implement",
		Attempt:       1,
		WorkspacePath: "/tmp/ws",
		Plan: contracts.ImplementationPlan{
			SchemaVersion: contracts.SchemaImplementationPlanV1,
			TaskID:        "task_1",
			Summary:       "Add retries",
			Steps:         []contracts.PlanStep{{ID: "step-1", Title: "Retry", Details: "Wrap client", DependsOn: []string{}}},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if err := res.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}

	if sb.lastCfg.Env["ANTHROPIC_BASE_URL"] != "http://host.docker.internal:49999" {
		t.Fatalf("ANTHROPIC_BASE_URL = %q", sb.lastCfg.Env["ANTHROPIC_BASE_URL"])
	}
	if sb.lastCfg.Env["ANTHROPIC_API_KEY"] != "factory-proxy-injected" {
		t.Fatalf("raw key should never be injected; got %q", sb.lastCfg.Env["ANTHROPIC_API_KEY"])
	}
	if res.Usage.InputTokens != 9000 || res.Usage.OutputTokens != 1200 || res.Usage.EstimatedCostUSD != 0.085 {
		t.Fatalf("unexpected usage: %+v", res.Usage)
	}
	if res.RawLogURI == "" {
		t.Fatal("expected persisted raw log URI")
	}
	if !strings.Contains(sb.lastCmd.Command, "--permission-mode acceptEdits") {
		t.Fatalf("expected acceptEdits flag, got %q", sb.lastCmd.Command)
	}
}

func TestClaudeCodeAgentSupportsOAuthTokenSubscriptionMode(t *testing.T) {
	sb := &recordingSandbox{
		out: contracts.ExecOutput{
			ExitCode: 0,
			Stdout:   `{"type":"result","subtype":"success","session_id":"sess_oauth","is_error":false,"result":"Done"}`,
		},
	}

	ag := NewClaudeCodeAgent(
		sb,
		nil,
		WithSandboxImage("factory-sandbox-agent:latest"),
		WithOAuthToken("sk-ant-oat01-test-token"),
	)

	res, err := ag.Execute(context.Background(), contracts.TaskAssignment{
		SchemaVersion:  contracts.SchemaTaskAssignmentV1,
		TaskID:         "task_oauth",
		WorkflowRunID:  "wfr_oauth",
		Mode:           "implement",
		Attempt:        1,
		WorkspacePath:  "/tmp/ws",
		PromptOverride: "Implement feature",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Status != "completed" || res.SessionID != "sess_oauth" {
		t.Fatalf("unexpected result: %+v", res)
	}
	if sb.lastCfg.NetworkMode != "bridge" {
		t.Fatalf("network mode = %q, want bridge", sb.lastCfg.NetworkMode)
	}
	if sb.lastCfg.Env["CLAUDE_CODE_OAUTH_TOKEN"] != "sk-ant-oat01-test-token" {
		t.Fatalf("expected CLAUDE_CODE_OAUTH_TOKEN in env, got %+v", sb.lastCfg.Env)
	}
	if _, hasAPIKey := sb.lastCfg.Env["ANTHROPIC_API_KEY"]; hasAPIKey {
		t.Fatalf("expected no ANTHROPIC_API_KEY in OAuth mode")
	}
}
