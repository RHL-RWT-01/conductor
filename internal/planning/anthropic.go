package planning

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

var _ Planner = (*AnthropicPlanner)(nil)

const (
	defaultAnthropicBaseURL = "https://api.anthropic.com"
	defaultAnthropicModel   = "claude-sonnet-4-20250514"
	anthropicAPIVersion     = "2023-06-01"
	defaultPlannerTimeout   = 90 * time.Second
)

// AnthropicPlanner produces implementation_plan/v1 artifacts via the Anthropic Messages API.
type AnthropicPlanner struct {
	apiKey     string
	baseURL    string
	model      string
	httpClient *http.Client
}

type AnthropicOption func(*AnthropicPlanner)

func WithBaseURL(raw string) AnthropicOption {
	return func(p *AnthropicPlanner) {
		p.baseURL = strings.TrimRight(raw, "/")
	}
}

func WithModel(model string) AnthropicOption {
	return func(p *AnthropicPlanner) {
		if strings.TrimSpace(model) != "" {
			p.model = strings.TrimSpace(model)
		}
	}
}

func WithHTTPClient(hc *http.Client) AnthropicOption {
	return func(p *AnthropicPlanner) {
		p.httpClient = hc
	}
}

func NewAnthropicPlanner(apiKey string, opts ...AnthropicOption) (*AnthropicPlanner, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("ANTHROPIC_API_KEY is required for AnthropicPlanner")
	}
	p := &AnthropicPlanner{
		apiKey:  strings.TrimSpace(apiKey),
		baseURL: defaultAnthropicBaseURL,
		model:   defaultAnthropicModel,
		httpClient: &http.Client{
			Timeout: defaultPlannerTimeout,
		},
	}
	for _, opt := range opts {
		opt(p)
	}
	return p, nil
}

func (p *AnthropicPlanner) Name() string {
	return "anthropic"
}

func (p *AnthropicPlanner) GeneratePlan(ctx context.Context, req PlanRequest) (PlanResponse, error) {
	systemPrompt := `You are a principal software architect inside Engineering Factory.
Analyze the engineering task and repository context and return ONLY a valid JSON object matching schema "implementation_plan/v1":
{
  "schema_version": "implementation_plan/v1",
  "task_id": "<task_id>",
  "summary": "concise summary of the change",
  "requirements": ["..."],
  "acceptance_criteria": ["..."],
  "affected_files": [{"path": "relative/path", "reason": "why"}],
  "steps": [{"id": "step-1", "title": "...", "details": "...", "depends_on": []}],
  "verification_plan": ["unit-tests", "vet", "build"],
  "risks": ["..."],
  "out_of_scope": ["..."]
}
Do not include prose outside the JSON object. Reference only real files or clearly marked new files.`

	userPrompt := buildPlanningPrompt(req)

	payload := map[string]any{
		"model":      p.model,
		"max_tokens": 4096,
		"system":     systemPrompt,
		"messages": []map[string]string{
			{"role": "user", "content": userPrompt},
		},
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return PlanResponse{}, fmt.Errorf("marshaling Anthropic request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		p.baseURL+"/v1/messages",
		bytes.NewReader(encoded),
	)
	if err != nil {
		return PlanResponse{}, fmt.Errorf("creating Anthropic request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", p.apiKey)
	httpReq.Header.Set("anthropic-version", anthropicAPIVersion)

	resp, err := p.httpClient.Do(httpReq)
	if err != nil {
		return PlanResponse{}, fmt.Errorf("calling Anthropic Messages API: %w", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return PlanResponse{}, fmt.Errorf("reading Anthropic response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(rawBody))
		if len(msg) > 512 {
			msg = msg[:512]
		}
		return PlanResponse{}, fmt.Errorf("Anthropic API failed (%d): %s", resp.StatusCode, msg)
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
		return PlanResponse{}, fmt.Errorf("decoding Anthropic API envelope: %w", err)
	}

	var textBuilder strings.Builder
	for _, block := range apiResp.Content {
		if block.Type == "text" {
			textBuilder.WriteString(block.Text)
		}
	}
	jsonText, err := extractJSONObject(textBuilder.String())
	if err != nil {
		return PlanResponse{}, fmt.Errorf("extracting plan JSON from model response: %w", err)
	}

	var plan contracts.ImplementationPlan
	if err := json.Unmarshal([]byte(jsonText), &plan); err != nil {
		return PlanResponse{}, fmt.Errorf("decoding implementation_plan/v1 JSON: %w", err)
	}
	normalizePlan(&plan, req.TaskID)
	if err := plan.Validate(); err != nil {
		return PlanResponse{}, fmt.Errorf("validating generated plan: %w", err)
	}

	modelUsed := apiResp.Model
	if modelUsed == "" {
		modelUsed = p.model
	}

	return PlanResponse{
		Plan:         plan,
		Provider:     p.Name(),
		Model:        modelUsed,
		InputTokens:  apiResp.Usage.InputTokens,
		OutputTokens: apiResp.Usage.OutputTokens,
	}, nil
}

func buildPlanningPrompt(req PlanRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Task ID: %s\n", req.TaskID)
	fmt.Fprintf(&b, "Repository: %s\n", req.RepoFullName)
	fmt.Fprintf(&b, "Title: %s\n\n", req.Title)
	if strings.TrimSpace(req.Description) != "" {
		fmt.Fprintf(&b, "Description:\n%s\n\n", req.Description)
	}
	if strings.TrimSpace(req.RepoInstructions) != "" {
		fmt.Fprintf(&b, "Repository Instructions & Skills (.factory.yaml):\n%s\n\n", strings.TrimSpace(req.RepoInstructions))
	}
	if req.PreviousPlan != nil && strings.TrimSpace(req.RevisionFeedback) != "" {
		prevJSON, _ := json.MarshalIndent(req.PreviousPlan, "", "  ")
		fmt.Fprintf(&b, "Previous Implementation Plan (to be revised):\n%s\n\n", string(prevJSON))
		fmt.Fprintf(&b, "Human Reviewer Revision Feedback (MUST address every point):\n%s\n\n", strings.TrimSpace(req.RevisionFeedback))
	}

	if len(req.Profile.Checks) > 0 {
		b.WriteString("Configured Verification Checks:\n")
		for _, c := range req.Profile.Checks {
			if c.Configured {
				fmt.Fprintf(&b, "- %s: %s\n", c.Kind, c.Command)
			}
		}
		b.WriteString("\n")
	}

	if len(req.Context.FileTree) > 0 {
		b.WriteString("Repository File Tree (bounded):\n")
		for _, p := range req.Context.FileTree {
			fmt.Fprintf(&b, "- %s\n", p)
		}
		b.WriteString("\n")
	}

	if len(req.Context.RelevantFiles) > 0 {
		b.WriteString("Most Relevant Source Files:\n")
		for _, rf := range req.Context.RelevantFiles {
			fmt.Fprintf(&b, "\n--- FILE: %s (score=%d) ---\n%s\n", rf.Path, rf.Score, rf.Snippet)
		}
	}

	return b.String()
}

func extractJSONObject(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	start := strings.IndexByte(trimmed, '{')
	end := strings.LastIndexByte(trimmed, '}')
	if start < 0 || end <= start {
		return "", errors.New("no JSON object found in model output")
	}
	return trimmed[start : end+1], nil
}
