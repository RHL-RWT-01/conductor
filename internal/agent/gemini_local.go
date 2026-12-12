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

var _ contracts.Agent = (*GeminiLocalAgent)(nil)

// GeminiLocalAgent invokes the Google Gemini CLI (`gemini`) inside the isolated task workspace.
type GeminiLocalAgent struct {
	binaryPath string
	model      string
	artifacts  contracts.ArtifactStore
}

func NewGeminiLocalAgent(binaryPath, model string, artStore contracts.ArtifactStore) (*GeminiLocalAgent, error) {
	bin := strings.TrimSpace(binaryPath)
	if bin == "" {
		bin = FindCLIBinary("GEMINI_BIN", "gemini")
	}
	if bin == "" {
		return nil, errors.New("gemini CLI binary not found; install @google/gemini-cli or set GEMINI_BIN")
	}
	return &GeminiLocalAgent{
		binaryPath: bin,
		model:      strings.TrimSpace(model),
		artifacts:  artStore,
	}, nil
}

func (a *GeminiLocalAgent) Name() string {
	return "gemini-cli"
}

func (a *GeminiLocalAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{
		SupportsReadOnlyMode: true,
		SupportsJSONStream:   true,
		SupportsCostMetadata: true,
		SupportsCancellation: true,
	}
}

func (a *GeminiLocalAgent) Inspect(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	assignment.Mode = "inspect"
	return a.run(ctx, assignment, true)
}

func (a *GeminiLocalAgent) Execute(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if assignment.Mode == "" {
		assignment.Mode = "implement"
	}
	return a.run(ctx, assignment, false)
}

func (a *GeminiLocalAgent) run(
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
	args := []string{"-p", prompt, "--output-format", "stream-json"}
	if !readOnly {
		args = append(args, "--yolo")
	}
	if model != "" {
		args = append(args, "-m", model)
	}
	if strings.TrimSpace(assignment.ResumeSessionID) != "" && !readOnly {
		args = append(args, "--resume", strings.TrimSpace(assignment.ResumeSessionID))
	}

	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, a.binaryPath, args...)
	cmd.Dir = assignment.WorkspacePath
	cmd.Env = filteredHostEnv()

	var stdout, stderr bytes.Buffer
	formattedSink := wrapFormattedLogSink(assignment.LogSink, func(line string) string {
		return formatGeminiStreamLine(line, nil)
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
		formatGeminiStreamLine(line, &parsed)
	}

	logURI := savePlainAgentLog(ctx, a.artifacts, assignment, "gemini", stdout.String(), stderr.String())
	if model == "" {
		model = "gemini-default"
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
		res.Error = "gemini CLI timed out"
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
		res.Error = fmt.Sprintf("gemini CLI failed (exit %d): %s", exitCode, detail)
	}

	if runErr != nil && exitCode == -1 {
		return res, fmt.Errorf("launching gemini CLI %q: %w", a.binaryPath, runErr)
	}
	return res, nil
}
