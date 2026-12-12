package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

func TestClaudeStreamJSONParser(t *testing.T) {
	ndjson := strings.Join([]string{
		`{"type":"system","subtype":"init","session_id":"sess_abc123456","model":"claude-sonnet-4-20250514"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"internal/api/tasks.go"}}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		`{"type":"result","subtype":"success","session_id":"sess_abc123456","is_error":false,"result":"Implemented retry backoff cleanly.","total_cost_usd":0.145,"usage":{"input_tokens":1200,"cache_read_input_tokens":300,"output_tokens":450}}`,
	}, "\n")

	var emitted []string
	var live harnessStreamSummary
	for _, line := range strings.Split(ndjson, "\n") {
		if msg := formatClaudeStreamLine(line, &live); msg != "" {
			emitted = append(emitted, msg)
		}
	}

	if len(emitted) != 4 {
		t.Fatalf("emitted %d lines (%v), want 4", len(emitted), emitted)
	}
	if !strings.Contains(emitted[1], "[tool] Read internal/api/tasks.go") {
		t.Fatalf("unexpected tool line: %q", emitted[1])
	}

	res := parseClaudeOutput(contracts.ExecOutput{Stdout: ndjson, DurationMS: 4200}, "claude-code", "claude-sonnet-4-20250514", "")
	if res.SessionID != "sess_abc123456" {
		t.Fatalf("SessionID = %q, want sess_abc123456", res.SessionID)
	}
	if res.Usage.InputTokens != 1500 || res.Usage.OutputTokens != 450 {
		t.Fatalf("usage tokens = (%d, %d), want (1500, 450)", res.Usage.InputTokens, res.Usage.OutputTokens)
	}
	if res.Usage.EstimatedCostUSD != 0.145 {
		t.Fatalf("cost = %f, want 0.145", res.Usage.EstimatedCostUSD)
	}
	if res.Summary != "Implemented retry backoff cleanly." {
		t.Fatalf("summary = %q", res.Summary)
	}
}

func TestCodexJSONLStreamParser(t *testing.T) {
	jsonl := strings.Join([]string{
		`{"type":"thread.started","thread_id":"thr_987654321"}`,
		`{"type":"item.started","item":{"type":"command_execution","command":"go test ./internal/api"}}`,
		`{"type":"item.completed","item":{"type":"agent_message","text":"All tests pass after adding idempotency header."}}`,
		`{"type":"turn.completed","usage":{"input_tokens":900,"output_tokens":210}}`,
	}, "\n")

	var summary harnessStreamSummary
	var lines []string
	for _, line := range strings.Split(jsonl, "\n") {
		if msg := formatCodexStreamLine(line, &summary); msg != "" {
			lines = append(lines, msg)
		}
	}

	if summary.SessionID != "thr_987654321" {
		t.Fatalf("SessionID = %q, want thr_987654321", summary.SessionID)
	}
	if summary.InputTokens != 900 || summary.OutputTokens != 210 {
		t.Fatalf("tokens = (%d, %d), want (900, 210)", summary.InputTokens, summary.OutputTokens)
	}
	if summary.FinalText != "All tests pass after adding idempotency header." {
		t.Fatalf("FinalText = %q", summary.FinalText)
	}
	if len(lines) < 3 || !strings.Contains(lines[1], "[bash] go test ./internal/api") {
		t.Fatalf("unexpected codex stream lines: %v", lines)
	}
}

func TestGeminiStreamJSONParser(t *testing.T) {
	ndjson := strings.Join([]string{
		`{"type":"init","session_id":"gem_sess_1","model":"gemini-2.5-pro"}`,
		`{"type":"tool_use","tool_name":"read_file","parameters":{"path":"README.md"}}`,
		`{"type":"result","status":"success","response":"Updated README badges.","stats":{"input_tokens":700,"output_tokens":180}}`,
	}, "\n")

	var summary harnessStreamSummary
	var lines []string
	for _, line := range strings.Split(ndjson, "\n") {
		if msg := formatGeminiStreamLine(line, &summary); msg != "" {
			lines = append(lines, msg)
		}
	}

	if summary.SessionID != "gem_sess_1" {
		t.Fatalf("SessionID = %q, want gem_sess_1", summary.SessionID)
	}
	if summary.InputTokens != 700 || summary.OutputTokens != 180 {
		t.Fatalf("tokens = (%d, %d), want (700, 180)", summary.InputTokens, summary.OutputTokens)
	}
	if summary.FinalText != "Updated README badges." {
		t.Fatalf("FinalText = %q", summary.FinalText)
	}
	if len(lines) < 2 || !strings.Contains(lines[1], "[tool] read_file README.md") {
		t.Fatalf("unexpected gemini lines: %v", lines)
	}
}

func TestCustomCommandAgentPassesEnvAndStreams(t *testing.T) {
	ag, err := NewCustomCommandAgent(`echo "mode=$FACTORY_MODE readonly=$FACTORY_READ_ONLY session=$FACTORY_SESSION_ID"`, "opencode-custom", nil)
	if err != nil {
		t.Fatalf("NewCustomCommandAgent: %v", err)
	}

	var streamed []string
	res, err := ag.Execute(context.Background(), contracts.TaskAssignment{
		SchemaVersion:   contracts.SchemaTaskAssignmentV1,
		TaskID:          "task_1",
		WorkflowRunID:   "wfr_1",
		Mode:            "repair",
		Attempt:         2,
		WorkspacePath:   t.TempDir(),
		ResumeSessionID: "sess_prev",
		PromptOverride:  "Fix failing unit test",
		LogSink: func(stream, level, line string) {
			streamed = append(streamed, line)
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if res.Status != "completed" {
		t.Fatalf("status = %q, want completed (err=%s)", res.Status, res.Error)
	}
	if !strings.Contains(res.Summary, "mode=repair readonly=false session=sess_prev") {
		t.Fatalf("unexpected summary: %q", res.Summary)
	}
	if len(streamed) == 0 {
		t.Fatalf("expected live streamed lines from CustomCommandAgent")
	}
}
