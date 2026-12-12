package review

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

var _ Reviewer = (*ClaudeCLIReviewer)(nil)

const defaultClaudeCLIReviewTimeout = 3 * time.Minute

// ClaudeCLIReviewer runs a fresh, read-only `claude` CLI invocation to produce
// an independent review_report/v1 using the user's Claude Code CLI session.
type ClaudeCLIReviewer struct {
	binaryPath string
	model      string
}

type ClaudeCLIReviewOption func(*ClaudeCLIReviewer)

func WithClaudeCLIReviewModel(model string) ClaudeCLIReviewOption {
	return func(r *ClaudeCLIReviewer) {
		if strings.TrimSpace(model) != "" {
			r.model = strings.TrimSpace(model)
		}
	}
}

func NewClaudeCLIReviewer(binaryPath string, opts ...ClaudeCLIReviewOption) (*ClaudeCLIReviewer, error) {
	if strings.TrimSpace(binaryPath) == "" {
		return nil, errors.New("claude CLI binary path is required")
	}
	r := &ClaudeCLIReviewer{
		binaryPath: strings.TrimSpace(binaryPath),
	}
	for _, opt := range opts {
		opt(r)
	}
	return r, nil
}

func (r *ClaudeCLIReviewer) Name() string {
	return "claude-cli-review"
}

func (r *ClaudeCLIReviewer) Review(ctx context.Context, req ReviewRequest) (ReviewResponse, error) {
	prompt := `You are an independent, skeptical principal code reviewer inside Engineering Factory.
Review the git diff against the approved implementation plan and structured verification report.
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
Use "block" only for genuine security bugs, broken requirements, empty/unrelated diffs, or dangerous scope creep.
Do not modify any files and do not include prose outside the JSON object.

` + buildReviewPrompt(req)

	args := []string{
		"-p",
		"--output-format", "json",
		"--permission-mode", "plan",
	}
	if r.model != "" {
		args = append(args, "--model", r.model)
	}

	cmdCtx, cancel := context.WithTimeout(ctx, defaultClaudeCLIReviewTimeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, r.binaryPath, args...)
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
		return ReviewResponse{}, fmt.Errorf("claude CLI reviewer failed: %w (%s)", err, msg)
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
	source := rawOut
	var inTok, outTok int64
	if err := json.Unmarshal([]byte(rawOut), &envelope); err == nil && envelope.Result != "" {
		if envelope.IsError {
			return ReviewResponse{}, fmt.Errorf("claude CLI reviewer error: %s", envelope.Result)
		}
		source = envelope.Result
		inTok = envelope.Usage.InputTokens
		outTok = envelope.Usage.OutputTokens
	}

	jsonText, err := extractJSONObject(source)
	if err != nil {
		return ReviewResponse{}, fmt.Errorf("extracting review JSON from claude CLI output: %w", err)
	}

	var report contracts.ReviewReport
	if err := json.Unmarshal([]byte(jsonText), &report); err != nil {
		return ReviewResponse{}, fmt.Errorf("decoding review_report/v1: %w", err)
	}
	normalizeReviewReport(&report, req.Title)
	if err := report.Validate(); err != nil {
		return ReviewResponse{}, fmt.Errorf("validating review report: %w", err)
	}

	modelUsed := r.model
	if modelUsed == "" {
		modelUsed = "claude-cli-default"
	}

	return ReviewResponse{
		Report:       report,
		Provider:     r.Name(),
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
