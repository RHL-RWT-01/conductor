package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/proxy"
	"github.com/rahul-rawat/engineering-factory/internal/sandbox"
)

var _ contracts.Agent = (*ClaudeCodeAgent)(nil)

const (
	defaultAgentTimeout = 15 * time.Minute
	defaultClaudeModel  = "claude-sonnet-4-20250514"
)

// ClaudeCodeAgent runs headless Claude Code inside an isolated Docker sandbox,
// routing API traffic through the host-side Anthropic egress proxy so raw keys
// never enter the container.
type ClaudeCodeAgent struct {
	sandbox      contracts.SandboxRunner
	artifacts    contracts.ArtifactStore
	sandboxImage string
	model        string
	proxyURL     string // host-side egress proxy URL (rewritten to host.docker.internal)
	oauthToken   string // optional CLAUDE_CODE_OAUTH_TOKEN for subscription-based cloud runs
	authDir      string // optional host ~/.claude dir mounted into /home/node/.claude
	limits       contracts.ResourceLimits
}

type ClaudeCodeOption func(*ClaudeCodeAgent)

func WithOAuthToken(token string) ClaudeCodeOption {
	return func(a *ClaudeCodeAgent) {
		a.oauthToken = strings.TrimSpace(token)
	}
}

func WithAuthDir(dir string) ClaudeCodeOption {
	return func(a *ClaudeCodeAgent) {
		a.authDir = strings.TrimSpace(dir)
	}
}

func WithSandboxImage(img string) ClaudeCodeOption {
	return func(a *ClaudeCodeAgent) {
		if strings.TrimSpace(img) != "" {
			a.sandboxImage = strings.TrimSpace(img)
		}
	}
}

func WithModel(model string) ClaudeCodeOption {
	return func(a *ClaudeCodeAgent) {
		if strings.TrimSpace(model) != "" {
			a.model = strings.TrimSpace(model)
		}
	}
}

func WithEgressProxyURL(url string) ClaudeCodeOption {
	return func(a *ClaudeCodeAgent) {
		a.proxyURL = strings.TrimSpace(url)
	}
}

func WithLimits(limits contracts.ResourceLimits) ClaudeCodeOption {
	return func(a *ClaudeCodeAgent) {
		a.limits = limits
	}
}

func NewClaudeCodeAgent(
	sb contracts.SandboxRunner,
	artStore contracts.ArtifactStore,
	opts ...ClaudeCodeOption,
) *ClaudeCodeAgent {
	a := &ClaudeCodeAgent{
		sandbox:      sb,
		artifacts:    artStore,
		sandboxImage: "factory-sandbox-go:latest",
		model:        defaultClaudeModel,
		limits:       sandbox.DefaultLimits(),
	}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

func (a *ClaudeCodeAgent) Name() string {
	return "claude-code"
}

func (a *ClaudeCodeAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{
		SupportsReadOnlyMode: true,
		SupportsJSONStream:   true,
		SupportsCostMetadata: true,
		SupportsCancellation: true,
	}
}

func (a *ClaudeCodeAgent) Inspect(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	assignment.Mode = "inspect"
	return a.run(ctx, assignment, true)
}

func (a *ClaudeCodeAgent) Execute(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if assignment.Mode == "" {
		assignment.Mode = "implement"
	}
	return a.run(ctx, assignment, false)
}

func (a *ClaudeCodeAgent) run(
	ctx context.Context,
	assignment contracts.TaskAssignment,
	readOnly bool,
) (contracts.AgentResult, error) {
	if err := assignment.Validate(); err != nil {
		return contracts.AgentResult{}, fmt.Errorf("invalid task assignment: %w", err)
	}

	timeout := defaultAgentTimeout
	if assignment.Constraints.TimeoutSeconds > 0 {
		timeout = time.Duration(assignment.Constraints.TimeoutSeconds) * time.Second
	}

	model := a.model
	if strings.TrimSpace(assignment.ModelOverride) != "" {
		model = strings.TrimSpace(assignment.ModelOverride)
	}

	prompt := buildAgentPrompt(assignment, readOnly)
	env := map[string]string{
		"FACTORY_PROMPT": prompt,
	}
	var extraMounts []string
	networkMode := "none"
	if a.proxyURL != "" {
		// Container only talks to host-side proxy; real ANTHROPIC_API_KEY stays on host.
		env["ANTHROPIC_BASE_URL"] = proxy.ContainerBaseURL(a.proxyURL)
		env["ANTHROPIC_API_KEY"] = "factory-proxy-injected"
		networkMode = "bridge"
	} else if a.oauthToken != "" {
		// Subscription-based cloud mode via `claude setup-token` (CLAUDE_CODE_OAUTH_TOKEN).
		env["CLAUDE_CODE_OAUTH_TOKEN"] = a.oauthToken
		networkMode = "bridge"
	} else if a.authDir != "" {
		// Mounted host ~/.claude login state for subscription-authenticated cloud hosts.
		extraMounts = append(extraMounts, a.authDir+":/home/node/.claude")
		networkMode = "bridge"
	}

	var parts []string
	parts = append(parts, `claude -p "$FACTORY_PROMPT" --output-format stream-json --verbose`)
	if model != "" {
		parts = append(parts, "--model", shellEscape(model))
	}
	if readOnly {
		parts = append(parts, "--permission-mode", "plan")
	} else {
		parts = append(parts,
			"--permission-mode", "acceptEdits",
			"--disallowedTools", shellEscape("Bash(git push:*)"),
		)
	}
	if strings.TrimSpace(assignment.ResumeSessionID) != "" && !readOnly {
		parts = append(parts, "--resume", shellEscape(strings.TrimSpace(assignment.ResumeSessionID)))
	}
	if assignment.Constraints.MaxTurns > 0 {
		parts = append(parts, "--max-turns", fmt.Sprintf("%d", assignment.Constraints.MaxTurns))
	}
	if assignment.Constraints.MaxBudgetUSD > 0 {
		parts = append(parts, "--max-budget-usd", fmt.Sprintf("%.2f", assignment.Constraints.MaxBudgetUSD))
	}
	cmdStr := strings.Join(parts, " ")

	out, err := a.sandbox.RunCommand(ctx, contracts.SandboxConfig{
		Image:         a.sandboxImage,
		WorkspaceDir:  assignment.WorkspacePath,
		ReadOnlyMount: readOnly,
		NetworkMode:   networkMode,
		Env:           env,
		ExtraMounts:   extraMounts,
		Limits:        a.limits,
		Timeout:       timeout,
		LogSink: wrapFormattedLogSink(assignment.LogSink, func(line string) string {
			return formatClaudeStreamLine(line, nil)
		}),
	}, contracts.CommandSpec{
		Name:    fmt.Sprintf("claude-%s-%d", assignment.Mode, assignment.Attempt),
		Command: cmdStr,
	})

	logURI := a.saveRawLog(ctx, assignment, out)
	if err != nil {
		return contracts.AgentResult{
			SchemaVersion: contracts.SchemaAgentResultV1,
			Provider:      a.Name(),
			Model:         model,
			Status:        "failed",
			ChangedFiles:  []string{},
			Commits:       []string{},
			Usage:         contracts.AgentUsage{DurationMS: out.DurationMS},
			RawLogURI:     logURI,
			Error:         err.Error(),
		}, err
	}

	res := parseClaudeOutput(out, a.Name(), model, logURI)
	if out.TimedOut {
		res.Status = "timed_out"
		res.Error = "agent execution timed out"
	} else if ctx.Err() != nil {
		res.Status = "cancelled"
		res.Error = ctx.Err().Error()
	} else if out.ExitCode != 0 && res.Status == "completed" {
		res.Status = "failed"
		res.Error = fmt.Sprintf("claude CLI exited with status %d", out.ExitCode)
	}

	return res, nil
}

func parseClaudeJSONOutput(out contracts.ExecOutput, provider, model, logURI string) contracts.AgentResult {
	res := contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      provider,
		Model:         model,
		Status:        "completed",
		Summary:       strings.TrimSpace(out.Stdout),
		ChangedFiles:  []string{},
		Commits:       []string{},
		Usage: contracts.AgentUsage{
			DurationMS: out.DurationMS,
		},
		RawLogURI: logURI,
	}

	var parsed struct {
		IsError      bool    `json:"is_error"`
		Result       string  `json:"result"`
		TotalCostUSD float64 `json:"total_cost_usd"`
		Usage        struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out.Stdout)), &parsed); err == nil {
		if parsed.Result != "" {
			res.Summary = parsed.Result
		}
		res.Usage.InputTokens = parsed.Usage.InputTokens
		res.Usage.OutputTokens = parsed.Usage.OutputTokens
		res.Usage.EstimatedCostUSD = parsed.TotalCostUSD
		if parsed.IsError {
			res.Status = "failed"
			res.Error = parsed.Result
		}
	}

	if len(res.Summary) > 2000 {
		res.Summary = res.Summary[:2000] + "..."
	}
	return res
}

func (a *ClaudeCodeAgent) saveRawLog(
	ctx context.Context,
	assignment contracts.TaskAssignment,
	out contracts.ExecOutput,
) string {
	if a.artifacts == nil {
		return ""
	}
	key := fmt.Sprintf("tasks/%s/%s-%s-attempt-%d.log", assignment.TaskID, assignment.WorkflowRunID, assignment.Mode, assignment.Attempt)
	payload := fmt.Sprintf("=== STDOUT ===\n%s\n=== STDERR ===\n%s\n", out.Stdout, out.Stderr)
	uri, err := a.artifacts.Put(ctx, key, []byte(payload), "text/plain")
	if err != nil {
		return ""
	}
	return uri
}

func buildAgentPrompt(assignment contracts.TaskAssignment, readOnly bool) string {
	if strings.TrimSpace(assignment.PromptOverride) != "" {
		return assignment.PromptOverride
	}

	var b strings.Builder
	if readOnly {
		b.WriteString("You are inspecting a repository in read-only mode. Do not modify files.\n\n")
	} else if assignment.Mode == "repair" {
		if strings.TrimSpace(assignment.ResumeSessionID) != "" {
			b.WriteString("Verification failed on your previous changes in this session. Fix ONLY the reported failures below while staying scoped to the approved plan. Do not run git push.\n\n")
		} else {
			b.WriteString("Previous verification failed. Fix ONLY the reported failures while keeping changes scoped to the approved plan. Do not run git push.\n\n")
		}
	} else {
		b.WriteString("Implement the approved engineering plan cleanly in the workspace. Follow any repository CLAUDE.md / AGENTS.md conventions. Do not run git push.\n\n")
	}

	if strings.TrimSpace(assignment.RepoInstructions) != "" {
		fmt.Fprintf(&b, "Repository Instructions & Skills (.factory.yaml):\n%s\n\n", strings.TrimSpace(assignment.RepoInstructions))
	}

	if strings.TrimSpace(assignment.ResumeSessionID) == "" || assignment.Mode != "repair" {
		planJSON, _ := json.MarshalIndent(assignment.Plan, "", "  ")
		fmt.Fprintf(&b, "Approved Plan (implementation_plan/v1):\n%s\n", string(planJSON))
	}

	if assignment.RepairContext != nil {
		repJSON, _ := json.MarshalIndent(assignment.RepairContext.PreviousReport, "", "  ")
		fmt.Fprintf(&b, "\nPrevious Verification Failure Report:\n%s\n", string(repJSON))
		if assignment.RepairContext.FailureSummary != "" {
			fmt.Fprintf(&b, "\nFailure Diagnostics:\n%s\n", assignment.RepairContext.FailureSummary)
		}
	}

	return b.String()
}

func shellEscape(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
