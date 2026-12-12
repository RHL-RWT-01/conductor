package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ contracts.Agent = (*CodexLocalAgent)(nil)

// CodexLocalAgent invokes the OpenAI Codex CLI (`codex exec`) inside the isolated task workspace.
type CodexLocalAgent struct {
	binaryPath string
	model      string
	artifacts  contracts.ArtifactStore
}

func NewCodexLocalAgent(binaryPath, model string, artStore contracts.ArtifactStore) (*CodexLocalAgent, error) {
	bin := strings.TrimSpace(binaryPath)
	if bin == "" {
		bin = FindCLIBinary("CODEX_BIN", "codex")
	}
	if bin == "" {
		return nil, errors.New("codex CLI binary not found; install @openai/codex or set CODEX_BIN")
	}
	return &CodexLocalAgent{
		binaryPath: bin,
		model:      strings.TrimSpace(model),
		artifacts:  artStore,
	}, nil
}

func (a *CodexLocalAgent) Name() string {
	return "codex-cli"
}

func (a *CodexLocalAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{
		SupportsReadOnlyMode: true,
		SupportsJSONStream:   true,
		SupportsCostMetadata: true,
		SupportsCancellation: true,
	}
}

func (a *CodexLocalAgent) Inspect(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	assignment.Mode = "inspect"
	return a.run(ctx, assignment, true)
}

func (a *CodexLocalAgent) Execute(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if assignment.Mode == "" {
		assignment.Mode = "implement"
	}
	return a.run(ctx, assignment, false)
}

func (a *CodexLocalAgent) run(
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

	args := []string{"exec"}
	if strings.TrimSpace(assignment.ResumeSessionID) != "" && !readOnly {
		args = append(args, "resume", strings.TrimSpace(assignment.ResumeSessionID))
	}
	args = append(args, "--json")
	if readOnly {
		args = append(args, "--sandbox", "read-only")
	} else {
		args = append(args, "--full-auto")
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	args = append(args, "-")

	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, a.binaryPath, args...)
	cmd.Dir = assignment.WorkspacePath
	cmd.Stdin = strings.NewReader(buildAgentPrompt(assignment, readOnly))
	cmd.Env = filteredHostEnv()

	var stdout, stderr bytes.Buffer
	formattedSink := wrapFormattedLogSink(assignment.LogSink, func(line string) string {
		return formatCodexStreamLine(line, nil)
	})
	outW := newLineStreamingWriter(&stdout, maxLocalOutputBytes, "agent", "stdout", formattedSink)
	errW := newLineStreamingWriter(&stderr, maxLocalOutputBytes, "agent", "stderr", assignment.LogSink)
	cmd.Stdout = outW
	cmd.Stderr = errW

	start := time.Now()
	runErr := cmd.Run()
	outW.Flush()
	errW.Flush()
	durationMS := time.Since(start).Milliseconds()

	exitCode := 0
	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
	}

	var parsed harnessStreamSummary
	for _, line := range strings.Split(stdout.String(), "\n") {
		formatCodexStreamLine(line, &parsed)
	}

	logURI := savePlainAgentLog(ctx, a.artifacts, assignment, "codex", stdout.String(), stderr.String())
	if model == "" {
		model = "codex-default"
	}

	summaryText := strings.TrimSpace(parsed.FinalText)
	if summaryText == "" {
		summaryText = truncateSummary(strings.TrimSpace(stdout.String()))
	}

	res := contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      a.Name(),
		Model:         model,
		SessionID:     parsed.SessionID,
		Status:        "completed",
		Summary:       summaryText,
		ChangedFiles:  []string{},
		Commits:       []string{},
		Usage: contracts.AgentUsage{
			InputTokens:  parsed.InputTokens,
			OutputTokens: parsed.OutputTokens,
			DurationMS:   durationMS,
		},
		RawLogURI: logURI,
	}

	switch {
	case errors.Is(cmdCtx.Err(), context.DeadlineExceeded):
		res.Status = "timed_out"
		res.Error = "codex CLI timed out"
	case ctx.Err() != nil:
		res.Status = "cancelled"
		res.Error = ctx.Err().Error()
	case runErr != nil || parsed.IsError:
		res.Status = "failed"
		detail := strings.TrimSpace(stderr.String())
		if detail == "" && parsed.IsError {
			detail = parsed.FinalText
		}
		if detail == "" && runErr != nil {
			detail = runErr.Error()
		}
		res.Error = fmt.Sprintf("codex CLI failed (exit %d): %s", exitCode, detail)
	}

	if runErr != nil && exitCode == -1 {
		return res, fmt.Errorf("launching codex CLI %q: %w", a.binaryPath, runErr)
	}
	return res, nil
}

func savePlainAgentLog(
	ctx context.Context,
	store contracts.ArtifactStore,
	assignment contracts.TaskAssignment,
	provider string,
	stdout, stderr string,
) string {
	if store == nil {
		return ""
	}
	key := fmt.Sprintf("tasks/%s/%s-%s-%s-attempt-%d.log",
		assignment.TaskID, assignment.WorkflowRunID, assignment.Mode, provider, assignment.Attempt)
	payload := fmt.Sprintf("=== STDOUT ===\n%s\n=== STDERR ===\n%s\n", stdout, stderr)
	uri, err := store.Put(ctx, key, []byte(payload), "text/plain")
	if err != nil {
		return ""
	}
	return uri
}

func truncateSummary(raw string) string {
	if len(raw) > 1000 {
		return raw[len(raw)-1000:]
	}
	if raw == "" {
		return "Completed execution"
	}
	return raw
}
