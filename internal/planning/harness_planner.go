package planning

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ Planner = (*HarnessPlanner)(nil)

// HarnessPlanner delegates planning directly to the configured coding harness
// (Claude Code, Codex, Gemini CLI, Antigravity, or custom CLI) in read-only
// Inspect() mode inside the checked-out repository workspace.
//
// Because the harness runs inside the real workspace, it can use its own native
// grep, file-read, and symbol tools to inspect the codebase instead of relying
// on a separate raw LLM API client or static file dumps.
type HarnessPlanner struct {
	agent contracts.Agent
}

func NewHarnessPlanner(ag contracts.Agent) (*HarnessPlanner, error) {
	if ag == nil {
		return nil, errors.New("harness agent is required")
	}
	return &HarnessPlanner{agent: ag}, nil
}

func (p *HarnessPlanner) Name() string {
	return "harness(" + p.agent.Name() + ")"
}

func (p *HarnessPlanner) GeneratePlan(ctx context.Context, req PlanRequest) (PlanResponse, error) {
	prompt := buildHarnessPlanPrompt(req)

	wfID := strings.TrimSpace(req.WorkflowRunID)
	if wfID == "" {
		wfID = "plan-" + req.TaskID
	}

	assignment := contracts.TaskAssignment{
		SchemaVersion:    contracts.SchemaTaskAssignmentV1,
		TaskID:           req.TaskID,
		WorkflowRunID:    wfID,
		Mode:             "inspect",
		Attempt:          1,
		WorkspacePath:    req.WorkspacePath,
		ProviderOverride: req.ProviderOverride,
		ModelOverride:    req.ModelOverride,
		PromptOverride:   prompt,
		Constraints: contracts.TaskConstraints{
			TimeoutSeconds:         300,
			AllowGitPush:           false,
			AllowDependencyChanges: false,
			MaxTurns:               12,
		},
		LogSink: req.LogSink,
	}

	res, err := p.agent.Inspect(ctx, assignment)
	if err != nil {
		return PlanResponse{}, fmt.Errorf("harness planner (%s) inspect failed: %w", p.agent.Name(), err)
	}
	if res.Status != "completed" {
		return PlanResponse{}, fmt.Errorf("harness planner (%s) ended with status %q: %s", res.Provider, res.Status, res.Error)
	}

	jsonText, err := extractJSONObject(res.Summary)
	if err != nil {
		return PlanResponse{}, fmt.Errorf("extracting implementation_plan/v1 JSON from harness %q output: %w", res.Provider, err)
	}

	var plan contracts.ImplementationPlan
	if err := json.Unmarshal([]byte(jsonText), &plan); err != nil {
		return PlanResponse{}, fmt.Errorf("decoding implementation_plan/v1 from harness %q: %w", res.Provider, err)
	}
	normalizePlan(&plan, req.TaskID)
	if err := plan.Validate(); err != nil {
		return PlanResponse{}, fmt.Errorf("validating harness plan: %w", err)
	}

	provider := res.Provider
	if provider == "" {
		provider = p.Name()
	}
	return PlanResponse{
		Plan:         plan,
		Provider:     provider,
		Model:        res.Model,
		InputTokens:  res.Usage.InputTokens,
		OutputTokens: res.Usage.OutputTokens,
	}, nil
}

func buildHarnessPlanPrompt(req PlanRequest) string {
	var b strings.Builder
	b.WriteString(`You are a principal software architect operating inside Conductor in READ-ONLY inspection mode.
Explore the repository workspace using your read/search tools as needed, follow any repository CLAUDE.md or AGENTS.md conventions, and return ONLY a valid JSON object matching schema "implementation_plan/v1":
{
  "schema_version": "implementation_plan/v1",
  "task_id": "` + req.TaskID + `",
  "summary": "concise summary of the planned engineering change",
  "requirements": ["..."],
  "acceptance_criteria": ["..."],
  "affected_files": [{"path": "relative/path", "reason": "why"}],
  "steps": [{"id": "step-1", "title": "...", "details": "...", "depends_on": []}],
  "verification_plan": ["unit-tests", "vet", "build"],
  "risks": ["..."],
  "out_of_scope": ["..."]
}
Rules:
- Do NOT edit, create, or delete any files.
- Output ONLY the raw JSON object with no markdown prose outside it.

`)
	b.WriteString(buildPlanningPrompt(req))
	return b.String()
}
