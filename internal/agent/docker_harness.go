package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/proxy"
	"github.com/rahul-rawat/engineering-factory/internal/sandbox"
)

var (
	_ contracts.Agent = (*CodexDockerAgent)(nil)
	_ contracts.Agent = (*GeminiDockerAgent)(nil)
)

// CodexDockerAgent runs OpenAI Codex CLI (`codex exec --json`) inside a hardened
// non-root Docker container, routing API requests through the host egress proxy
// so raw OPENAI_API_KEY never enters the container.
type CodexDockerAgent struct {
	sandbox      contracts.SandboxRunner
	artifacts    contracts.ArtifactStore
	sandboxImage string
	model        string
	proxyURL     string
	authDir      string
	limits       contracts.ResourceLimits
}

func NewCodexDockerAgent(
	sb contracts.SandboxRunner,
	artStore contracts.ArtifactStore,
	sandboxImage string,
	model string,
	proxyURL string,
	authDir string,
) *CodexDockerAgent {
	if strings.TrimSpace(sandboxImage) == "" {
		sandboxImage = "factory-sandbox-agent:latest"
	}
	return &CodexDockerAgent{
		sandbox:      sb,
		artifacts:    artStore,
		sandboxImage: strings.TrimSpace(sandboxImage),
		model:        strings.TrimSpace(model),
		proxyURL:     strings.TrimSpace(proxyURL),
		authDir:      strings.TrimSpace(authDir),
		limits:       sandbox.DefaultLimits(),
	}
}

func (a *CodexDockerAgent) Name() string { return "codex-docker" }

func (a *CodexDockerAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{
		SupportsReadOnlyMode: true,
		SupportsJSONStream:   true,
		SupportsCostMetadata: true,
		SupportsCancellation: true,
	}
}

func (a *CodexDockerAgent) Inspect(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	assignment.Mode = "inspect"
	return a.run(ctx, assignment, true)
}

func (a *CodexDockerAgent) Execute(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if assignment.Mode == "" {
		assignment.Mode = "implement"
	}
	return a.run(ctx, assignment, false)
}

func (a *CodexDockerAgent) run(ctx context.Context, assignment contracts.TaskAssignment, readOnly bool) (contracts.AgentResult, error) {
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
		base := strings.TrimRight(proxy.ContainerBaseURL(a.proxyURL), "/")
		env["OPENAI_BASE_URL"] = base + "/openai/v1"
		env["OPENAI_API_KEY"] = "factory-proxy-injected"
		networkMode = "bridge"
	} else if a.authDir != "" {
		extraMounts = append(extraMounts, a.authDir+":/home/node/.codex")
		networkMode = "bridge"
	}

	var parts []string
	parts = append(parts, `printf '%s' "$FACTORY_PROMPT" | codex exec`)
	if strings.TrimSpace(assignment.ResumeSessionID) != "" && !readOnly {
		parts = append(parts, "resume", shellEscape(strings.TrimSpace(assignment.ResumeSessionID)))
	}
	parts = append(parts, "--json")
	if readOnly {
		parts = append(parts, "--sandbox", "read-only")
	} else {
		parts = append(parts, "--full-auto")
	}
	if model != "" {
		parts = append(parts, "--model", shellEscape(model))
	}
	parts = append(parts, "-")
	cmdStr := strings.Join(parts, " ")

	var liveSummary harnessStreamSummary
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
			return formatCodexStreamLine(line, nil)
		}),
	}, contracts.CommandSpec{
		Name:    fmt.Sprintf("codex-%s-%d", assignment.Mode, assignment.Attempt),
		Command: cmdStr,
	})

	for _, line := range strings.Split(out.Stdout, "\n") {
		formatCodexStreamLine(line, &liveSummary)
	}

	logURI := savePlainAgentLog(ctx, a.artifacts, assignment, "codex-docker", out.Stdout, out.Stderr)
	modelLabel := nonEmptyOr(model, "codex-default")

	if err != nil {
		return contracts.AgentResult{
			SchemaVersion: contracts.SchemaAgentResultV1,
			Provider:      a.Name(),
			Model:         modelLabel,
			SessionID:     liveSummary.SessionID,
			Status:        "failed",
			ChangedFiles:  []string{},
			Commits:       []string{},
			Usage:         contracts.AgentUsage{DurationMS: out.DurationMS},
			RawLogURI:     logURI,
			Error:         err.Error(),
		}, err
	}

	summaryText := strings.TrimSpace(liveSummary.FinalText)
	if summaryText == "" {
		summaryText = truncateSummary(strings.TrimSpace(out.Stdout))
	}
	res := contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      a.Name(),
		Model:         modelLabel,
		SessionID:     liveSummary.SessionID,
		Status:        "completed",
		Summary:       summaryText,
		ChangedFiles:  []string{},
		Commits:       []string{},
		Usage: contracts.AgentUsage{
			InputTokens:  liveSummary.InputTokens,
			OutputTokens: liveSummary.OutputTokens,
			DurationMS:   out.DurationMS,
		},
		RawLogURI: logURI,
	}

	if out.TimedOut {
		res.Status = "timed_out"
		res.Error = "codex docker agent timed out"
	} else if ctx.Err() != nil {
		res.Status = "cancelled"
		res.Error = ctx.Err().Error()
	} else if out.ExitCode != 0 || liveSummary.IsError {
		res.Status = "failed"
		res.Error = nonEmptyOr(strings.TrimSpace(out.Stderr), fmt.Sprintf("codex CLI exited with status %d", out.ExitCode))
	}
	return res, nil
}

// GeminiDockerAgent runs Google Gemini CLI (`gemini --output-format stream-json`) inside
// a hardened non-root Docker container, routing API requests through the host egress proxy
// so raw GEMINI_API_KEY never enters the container.
type GeminiDockerAgent struct {
	sandbox      contracts.SandboxRunner
	artifacts    contracts.ArtifactStore
	sandboxImage string
	model        string
	proxyURL     string
	authDir      string
	limits       contracts.ResourceLimits
}

func NewGeminiDockerAgent(
	sb contracts.SandboxRunner,
	artStore contracts.ArtifactStore,
	sandboxImage string,
	model string,
	proxyURL string,
	authDir string,
) *GeminiDockerAgent {
	if strings.TrimSpace(sandboxImage) == "" {
		sandboxImage = "factory-sandbox-agent:latest"
	}
	return &GeminiDockerAgent{
		sandbox:      sb,
		artifacts:    artStore,
		sandboxImage: strings.TrimSpace(sandboxImage),
		model:        strings.TrimSpace(model),
		proxyURL:     strings.TrimSpace(proxyURL),
		authDir:      strings.TrimSpace(authDir),
		limits:       sandbox.DefaultLimits(),
	}
}

func (a *GeminiDockerAgent) Name() string { return "gemini-docker" }

func (a *GeminiDockerAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{
		SupportsReadOnlyMode: true,
		SupportsJSONStream:   true,
		SupportsCostMetadata: true,
		SupportsCancellation: true,
	}
}

func (a *GeminiDockerAgent) Inspect(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	assignment.Mode = "inspect"
	return a.run(ctx, assignment, true)
}

func (a *GeminiDockerAgent) Execute(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if assignment.Mode == "" {
		assignment.Mode = "implement"
	}
	return a.run(ctx, assignment, false)
}

func (a *GeminiDockerAgent) run(ctx context.Context, assignment contracts.TaskAssignment, readOnly bool) (contracts.AgentResult, error) {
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
		base := strings.TrimRight(proxy.ContainerBaseURL(a.proxyURL), "/")
		env["GOOGLE_GEMINI_BASE_URL"] = base + "/gemini"
		env["GEMINI_API_KEY"] = "factory-proxy-injected"
		networkMode = "bridge"
	} else if a.authDir != "" {
		extraMounts = append(extraMounts, a.authDir+":/home/node/.gemini")
		networkMode = "bridge"
	}

	var parts []string
	parts = append(parts, `gemini -p "$FACTORY_PROMPT" --output-format stream-json`)
	if !readOnly {
		parts = append(parts, "--yolo")
	}
	if model != "" {
		parts = append(parts, "-m", shellEscape(model))
	}
	if strings.TrimSpace(assignment.ResumeSessionID) != "" && !readOnly {
		parts = append(parts, "--resume", shellEscape(strings.TrimSpace(assignment.ResumeSessionID)))
	}
	cmdStr := strings.Join(parts, " ")

	var liveSummary harnessStreamSummary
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
			return formatGeminiStreamLine(line, nil)
		}),
	}, contracts.CommandSpec{
		Name:    fmt.Sprintf("gemini-%s-%d", assignment.Mode, assignment.Attempt),
		Command: cmdStr,
	})

	for _, line := range strings.Split(out.Stdout, "\n") {
		formatGeminiStreamLine(line, &liveSummary)
	}

	logURI := savePlainAgentLog(ctx, a.artifacts, assignment, "gemini-docker", out.Stdout, out.Stderr)
	modelLabel := nonEmptyOr(model, "gemini-default")

	if err != nil {
		return contracts.AgentResult{
			SchemaVersion: contracts.SchemaAgentResultV1,
			Provider:      a.Name(),
			Model:         modelLabel,
			SessionID:     liveSummary.SessionID,
			Status:        "failed",
			ChangedFiles:  []string{},
			Commits:       []string{},
			Usage:         contracts.AgentUsage{DurationMS: out.DurationMS},
			RawLogURI:     logURI,
			Error:         err.Error(),
		}, err
	}

	summaryText := strings.TrimSpace(liveSummary.FinalText)
	if summaryText == "" {
		summaryText = truncateSummary(strings.TrimSpace(out.Stdout))
	}
	res := contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      a.Name(),
		Model:         modelLabel,
		SessionID:     liveSummary.SessionID,
		Status:        "completed",
		Summary:       summaryText,
		ChangedFiles:  []string{},
		Commits:       []string{},
		Usage: contracts.AgentUsage{
			InputTokens:  liveSummary.InputTokens,
			OutputTokens: liveSummary.OutputTokens,
			DurationMS:   out.DurationMS,
		},
		RawLogURI: logURI,
	}

	if out.TimedOut {
		res.Status = "timed_out"
		res.Error = "gemini docker agent timed out"
	} else if ctx.Err() != nil {
		res.Status = "cancelled"
		res.Error = ctx.Err().Error()
	} else if out.ExitCode != 0 || liveSummary.IsError {
		res.Status = "failed"
		res.Error = nonEmptyOr(strings.TrimSpace(out.Stderr), fmt.Sprintf("gemini CLI exited with status %d", out.ExitCode))
	}
	return res, nil
}
