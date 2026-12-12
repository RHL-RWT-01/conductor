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

var _ contracts.Agent = (*AntigravityLocalAgent)(nil)

// AntigravityLocalAgent invokes the Antigravity CLI (`agy`) harness directly inside
// the isolated task workspace, supporting read-only inspection, implementation, and repair.
type AntigravityLocalAgent struct {
	binaryPath string
	model      string
	artifacts  contracts.ArtifactStore
}

func NewAntigravityLocalAgent(binaryPath, model string, artStore contracts.ArtifactStore) (*AntigravityLocalAgent, error) {
	bin := strings.TrimSpace(binaryPath)
	if bin == "" {
		bin = FindCLIBinary("AGY_BIN", "agy")
	}
	if bin == "" {
		return nil, errors.New("antigravity CLI binary not found; install agy or set AGY_BIN")
	}
	return &AntigravityLocalAgent{
		binaryPath: bin,
		model:      strings.TrimSpace(model),
		artifacts:  artStore,
	}, nil
}

func (a *AntigravityLocalAgent) Name() string {
	return "agy-cli"
}

func (a *AntigravityLocalAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{
		SupportsReadOnlyMode: true,
		SupportsJSONStream:   false,
		SupportsCostMetadata: false,
		SupportsCancellation: true,
	}
}

func (a *AntigravityLocalAgent) Inspect(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	assignment.Mode = "inspect"
	return a.run(ctx, assignment, true)
}

func (a *AntigravityLocalAgent) Execute(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if assignment.Mode == "" {
		assignment.Mode = "implement"
	}
	return a.run(ctx, assignment, false)
}

func (a *AntigravityLocalAgent) run(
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
	args := []string{"chat", "--prompt", prompt, "--non-interactive"}
	if readOnly {
		args = append(args, "--read-only")
	}
	if model != "" {
		args = append(args, "--model", model)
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
	outW := newLineStreamingWriter(&stdout, maxLocalOutputBytes, "agent", "stdout", assignment.LogSink)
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

	logURI := savePlainAgentLog(ctx, a.artifacts, assignment, "agy", stdout.String(), stderr.String())
	if model == "" {
		model = "agy-default"
	}

	res := contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      a.Name(),
		Model:         model,
		Status:        "completed",
		Summary:       truncateSummary(strings.TrimSpace(stdout.String())),
		ChangedFiles:  []string{},
		Commits:       []string{},
		Usage:         contracts.AgentUsage{DurationMS: durationMS},
		RawLogURI:     logURI,
	}

	switch {
	case errors.Is(cmdCtx.Err(), context.DeadlineExceeded):
		res.Status = "timed_out"
		res.Error = "agy CLI timed out"
	case ctx.Err() != nil:
		res.Status = "cancelled"
		res.Error = ctx.Err().Error()
	case runErr != nil:
		res.Status = "failed"
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = runErr.Error()
		}
		res.Error = fmt.Sprintf("agy CLI failed (exit %d): %s", exitCode, detail)
	}

	if runErr != nil && exitCode == -1 {
		return res, fmt.Errorf("launching agy CLI %q: %w", a.binaryPath, runErr)
	}
	return res, nil
}
