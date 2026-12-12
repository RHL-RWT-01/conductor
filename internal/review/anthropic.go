package review

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ Reviewer = (*AnthropicReviewer)(nil)

const (
	defaultAnthropicBaseURL = "https://api.anthropic.com"
	defaultReviewModel      = "claude-sonnet-4-20250514"
	anthropicAPIVersion     = "2023-06-01"
	defaultReviewTimeout    = 90 * time.Second
)

// AnthropicReviewer inspects diffs in a fresh, read-only LLM session with no implementer history.
type AnthropicReviewer struct {
	apiKey     string
	baseURL    string
	model      string
	httpClient *http.Client
}

type AnthropicOption func(*AnthropicReviewer)

func WithBaseURL(raw string) AnthropicOption {
	return func(r *AnthropicReviewer) {
		r.baseURL = strings.TrimRight(raw, "/")
	}
}

func WithModel(model string) AnthropicOption {
	return func(r *AnthropicReviewer) {
		if strings.TrimSpace(model) != "" {
			r.model = strings.TrimSpace(model)
		}
	}
}

func WithHTTPClient(hc *http.Client) AnthropicOption {
	return func(r *AnthropicReviewer) {
		r.httpClient = hc
	}
}

func NewAnthropicReviewer(apiKey string, opts ...AnthropicOption) (*AnthropicReviewer, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("ANTHROPIC_API_KEY is required for AnthropicReviewer")
	}
	r := &AnthropicReviewer{
		apiKey:  strings.TrimSpace(apiKey),
		baseURL: defaultAnthropicBaseURL,
		model:   defaultReviewModel,
		httpClient: &http.Client{
			Timeout: defaultReviewTimeout,
		},
	}
	for _, opt := range opts {
		opt(r)
	}
	return r, nil
}

func (r *AnthropicReviewer) Name() string {
	return "anthropic-review"
}

func (r *AnthropicReviewer) Review(ctx context.Context, req ReviewRequest) (ReviewResponse, error) {
	systemPrompt := `You are an independent, skeptical principal code reviewer inside Engineering Factory.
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
Use "block" only for genuine security bugs, broken requirements, empty/unrelated diffs, or dangerous scope creep.`

	userPrompt := buildReviewPrompt(req)
	payload := map[string]any{
		"model":      r.model,
		"max_tokens": 4096,
		"system":     systemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": userPrompt},
		},
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return ReviewResponse{}, fmt.Errorf("marshaling review request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, r.baseURL+"/v1/messages", bytes.NewReader(encoded))
	if err != nil {
		return ReviewResponse{}, fmt.Errorf("creating review HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", r.apiKey)
	httpReq.Header.Set("anthropic-version", anthropicAPIVersion)

	resp, err := r.httpClient.Do(httpReq)
	if err != nil {
		return ReviewResponse{}, fmt.Errorf("calling Anthropic review API: %w", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return ReviewResponse{}, fmt.Errorf("reading review response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(rawBody))
		if len(msg) > 512 {
			msg = msg[:512]
		}
		return ReviewResponse{}, fmt.Errorf("Anthropic review API failed (%d): %s", resp.StatusCode, msg)
	}

	var apiResp struct {
		Model   string `json:"model"`
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(rawBody, &apiResp); err != nil {
		return ReviewResponse{}, fmt.Errorf("decoding Anthropic review envelope: %w", err)
	}

	var b strings.Builder
	for _, block := range apiResp.Content {
		if block.Type == "text" {
			b.WriteString(block.Text)
		}
	}
	jsonText, err := extractJSONObject(b.String())
	if err != nil {
		return ReviewResponse{}, fmt.Errorf("extracting review JSON: %w", err)
	}

	var report contracts.ReviewReport
	if err := json.Unmarshal([]byte(jsonText), &report); err != nil {
		return ReviewResponse{}, fmt.Errorf("decoding review_report/v1: %w", err)
	}
	normalizeReviewReport(&report, req.Title)
	if err := report.Validate(); err != nil {
		return ReviewResponse{}, fmt.Errorf("validating review report: %w", err)
	}

	modelUsed := apiResp.Model
	if modelUsed == "" {
		modelUsed = r.model
	}

	return ReviewResponse{
		Report:       report,
		Provider:     r.Name(),
		Model:        modelUsed,
		InputTokens:  apiResp.Usage.InputTokens,
		OutputTokens: apiResp.Usage.OutputTokens,
	}, nil
}

func buildReviewPrompt(req ReviewRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Repository: %s\nTask: %s (%s)\n", req.RepoFullName, req.Title, req.TaskID)
	if req.Description != "" {
		fmt.Fprintf(&b, "\nDescription:\n%s\n", req.Description)
	}
	planJSON, _ := json.MarshalIndent(req.Plan, "", "  ")
	fmt.Fprintf(&b, "\nApproved Plan:\n%s\n", string(planJSON))

	verifyJSON, _ := json.MarshalIndent(req.VerificationReport, "", "  ")
	fmt.Fprintf(&b, "\nVerification Evidence:\n%s\n", string(verifyJSON))

	fmt.Fprintf(&b, "\nChanged Files (%d): %s\n", len(req.ChangedFiles), strings.Join(req.ChangedFiles, ", "))
	fmt.Fprintf(&b, "\nGit Diff (truncated=%v):\n%s\n", req.DiffTruncated, req.Diff)
	return b.String()
}

func extractJSONObject(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end <= start {
		return "", errors.New("no JSON object found in review response")
	}
	return trimmed[start : end+1], nil
}
