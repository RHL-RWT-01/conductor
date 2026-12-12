package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ Reviewer = (*HarnessReviewer)(nil)

// HarnessReviewer runs a completely FRESH, zero-memory, read-only Inspect()
// session on the configured coding harness (Claude Code, Codex, Gemini CLI,
// Antigravity, or custom CLI) so the reviewer never shares the implementer's
// session history while still being able to inspect surrounding repo files.
type HarnessReviewer struct {
	agent contracts.Agent
}

func NewHarnessReviewer(ag contracts.Agent) (*HarnessReviewer, error) {
	if ag == nil {
		return nil, errors.New("harness agent is required")
	}
	return &HarnessReviewer{agent: ag}, nil
}

func (r *HarnessReviewer) Name() string {
	return "harness-review(" + r.agent.Name() + ")"
}

func (r *HarnessReviewer) Review(ctx context.Context, req ReviewRequest) (ReviewResponse, error) {
	prompt := buildHarnessReviewPrompt(req)

	wfID := strings.TrimSpace(req.WorkflowRunID)
	if wfID == "" {
		wfID = "review-" + req.TaskID
	}

	// Strictly NO ResumeSessionID: review must always be a fresh, independent context.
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
			MaxTurns:               10,
		},
		LogSink: req.LogSink,
	}

	res, err := r.agent.Inspect(ctx, assignment)
	if err != nil {
		return ReviewResponse{}, fmt.Errorf("harness reviewer (%s) inspect failed: %w", r.agent.Name(), err)
	}
	if res.Status != "completed" {
		return ReviewResponse{}, fmt.Errorf("harness reviewer (%s) ended with status %q: %s", res.Provider, res.Status, res.Error)
	}

	jsonText, err := extractJSONObject(res.Summary)
	if err != nil {
		return ReviewResponse{}, fmt.Errorf("extracting review_report/v1 JSON from harness %q output: %w", res.Provider, err)
	}

	var report contracts.ReviewReport
	if err := json.Unmarshal([]byte(jsonText), &report); err != nil {
		return ReviewResponse{}, fmt.Errorf("decoding review_report/v1 from harness %q: %w", res.Provider, err)
	}
	normalizeReviewReport(&report, req.Title)
	if err := report.Validate(); err != nil {
		return ReviewResponse{}, fmt.Errorf("validating harness review report: %w", err)
	}

	provider := res.Provider
	if provider == "" {
		provider = r.Name()
	}
	return ReviewResponse{
		Report:       report,
		Provider:     provider,
		Model:        res.Model,
		InputTokens:  res.Usage.InputTokens,
		OutputTokens: res.Usage.OutputTokens,
	}, nil
}

func buildHarnessReviewPrompt(req ReviewRequest) string {
	var b strings.Builder
	b.WriteString(`You are an independent, skeptical principal code reviewer operating inside Conductor in READ-ONLY mode.
Review the git diff against the approved implementation plan and offline verification report. You may read surrounding files in the workspace to verify edge cases, callers, and security boundaries.
Return ONLY a valid JSON object matching schema "review_report/v1":
{
  "schema_version": "review_report/v1",
  "verdict": "approve | approve_with_notes | block",
  "summary": "concise review summary",
  "requirements_coverage": [{"requirement": "...", "status": "met | partial | missing", "evidence": "..."}],
  "findings": [{"severity": "high | medium | low", "file": "path", "line": 0, "message": "..."}],
  "risks": ["..."],
  "recommended_pr_title": "concise PR title"
}
Rules:
- Use "block" only for genuine security vulnerabilities, broken requirements, empty/unrelated diffs, or dangerous scope creep.
- Do NOT modify any files.
- Output ONLY the raw JSON object with no markdown prose outside it.

`)
	b.WriteString(buildReviewPrompt(req))
	return b.String()
}
