package planning

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ Planner = (*ClaudeCLIPlanner)(nil)

const defaultClaudeCLIPlanTimeout = 3 * time.Minute

// ClaudeCLIPlanner invokes the local `claude` CLI in read-only print mode
// to generate a validated implementation_plan/v1 using the user's Claude Code session.
type ClaudeCLIPlanner struct {
	binaryPath string
	model      string
}

type ClaudeCLIOption func(*ClaudeCLIPlanner)

func WithClaudeCLIModel(model string) ClaudeCLIOption {
	return func(p *ClaudeCLIPlanner) {
		if strings.TrimSpace(model) != "" {
			p.model = strings.TrimSpace(model)
		}
	}
}

func NewClaudeCLIPlanner(binaryPath string, opts ...ClaudeCLIOption) (*ClaudeCLIPlanner, error) {
	if strings.TrimSpace(binaryPath) == "" {
		return nil, errors.New("claude CLI binary path is required")
	}
	p := &ClaudeCLIPlanner{
		binaryPath: strings.TrimSpace(binaryPath),
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

func (p *ClaudeCLIPlanner) Name() string {
	return "claude-cli"
}

func (p *ClaudeCLIPlanner) GeneratePlan(ctx context.Context, req PlanRequest) (PlanResponse, error) {
	prompt := `You are a principal software architect inside Engineering Factory.
Analyze the task and repository context below and return ONLY a valid JSON object matching schema "implementation_plan/v1":
{
  "schema_version": "implementation_plan/v1",
  "task_id": "` + req.TaskID + `",
  "summary": "concise summary of the change",
  "requirements": ["..."],
  "acceptance_criteria": ["..."],
  "affected_files": [{"path": "relative/path", "reason": "why"}],
  "steps": [{"id": "step-1", "title": "...", "details": "...", "depends_on": []}],
  "verification_plan": ["unit-tests", "vet", "build"],
  "risks": ["..."],
  "out_of_scope": ["..."]
}
Do not edit any files and do not include prose outside the JSON object.

` + buildPlanningPrompt(req)

	args := []string{
		"-p",
		"--output-format", "json",
		"--permission-mode", "plan",
	}
	if p.model != "" {
		args = append(args, "--model", p.model)
	}

	cmdCtx, cancel := context.WithTimeout(ctx, defaultClaudeCLIPlanTimeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, p.binaryPath, args...)
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Env = stripNestedClaudeEnv()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return PlanResponse{}, fmt.Errorf("claude CLI planner failed: %w (%s)", err, msg)
	}

	var envelope struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
		Usage   struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}

	rawOut := strings.TrimSpace(stdout.String())
	planSource := rawOut
	var inTok, outTok int64
	if err := json.Unmarshal([]byte(rawOut), &envelope); err == nil && envelope.Result != "" {
		if envelope.IsError {
			return PlanResponse{}, fmt.Errorf("claude CLI planner error: %s", envelope.Result)
		}
		planSource = envelope.Result
		inTok = envelope.Usage.InputTokens
		outTok = envelope.Usage.OutputTokens
	}

	jsonText, err := extractJSONObject(planSource)
	if err != nil {
		return PlanResponse{}, fmt.Errorf("extracting plan JSON from claude CLI output: %w", err)
	}

	var plan contracts.ImplementationPlan
	if err := json.Unmarshal([]byte(jsonText), &plan); err != nil {
		return PlanResponse{}, fmt.Errorf("decoding implementation_plan/v1 JSON: %w", err)
	}
	normalizePlan(&plan, req.TaskID)
	if err := plan.Validate(); err != nil {
		return PlanResponse{}, fmt.Errorf("validating generated plan: %w", err)
	}

	modelUsed := p.model
	if modelUsed == "" {
		modelUsed = "claude-cli-default"
	}

	return PlanResponse{
		Plan:         plan,
		Provider:     p.Name(),
		Model:        modelUsed,
		InputTokens:  inTok,
		OutputTokens: outTok,
	}, nil
}

func stripNestedClaudeEnv() []string {
	raw := os.Environ()
	out := make([]string, 0, len(raw))
	for _, kv := range raw {
		if strings.HasPrefix(kv, "CLAUDECODE=") {
			continue
		}
		out = append(out, kv)
	}
	return out
}
