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

var _ contracts.Agent = (*CustomCommandAgent)(nil)

// CustomCommandAgent lets operators plug in ANY external coding harness CLI
// (e.g. opencode, aider, cursor-agent, or an internal agent) via FACTORY_CUSTOM_HARNESS_CMD.
//
// The shell command receives:
//   - stdin: the full task/inspect prompt
//   - cwd:   the isolated standalone task clone directory
//   - env:   FACTORY_PROMPT, FACTORY_WORKSPACE, FACTORY_MODE ("implement"|"repair"|"inspect"),
//     FACTORY_READ_ONLY ("true"|"false"), FACTORY_MODEL, FACTORY_SESSION_ID
type CustomCommandAgent struct {
	command   string
	name      string
	artifacts contracts.ArtifactStore
}

func NewCustomCommandAgent(command, name string, artStore contracts.ArtifactStore) (*CustomCommandAgent, error) {
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return nil, errors.New("custom harness command is required")
	}
	n := strings.TrimSpace(name)
	if n == "" {
		n = "custom-cli"
	}
	return &CustomCommandAgent{
		command:   cmd,
		name:      n,
		artifacts: artStore,
	}, nil
}

func (a *CustomCommandAgent) Name() string {
	return a.name
}

func (a *CustomCommandAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{
		SupportsReadOnlyMode: true,
		SupportsJSONStream:   false,
		SupportsCostMetadata: false,
		SupportsCancellation: true,
	}
}

func (a *CustomCommandAgent) Inspect(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	assignment.Mode = "inspect"
	return a.run(ctx, assignment, true)
}

func (a *CustomCommandAgent) Execute(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if assignment.Mode == "" {
		assignment.Mode = "implement"
	}
	return a.run(ctx, assignment, false)
}

func (a *CustomCommandAgent) run(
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

	prompt := buildAgentPrompt(assignment, readOnly)
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, "sh", "-c", a.command)
	cmd.Dir = assignment.WorkspacePath
	cmd.Stdin = strings.NewReader(prompt)

	readOnlyFlag := "false"
	if readOnly {
		readOnlyFlag = "true"
	}
	env := filteredHostEnv()
	env = append(env,
		"FACTORY_PROMPT="+prompt,
		"FACTORY_WORKSPACE="+assignment.WorkspacePath,
		"FACTORY_MODE="+assignment.Mode,
		"FACTORY_READ_ONLY="+readOnlyFlag,
		"FACTORY_MODEL="+strings.TrimSpace(assignment.ModelOverride),
		"FACTORY_SESSION_ID="+strings.TrimSpace(assignment.ResumeSessionID),
	)
	cmd.Env = env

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

	logURI := savePlainAgentLog(ctx, a.artifacts, assignment, a.name, stdout.String(), stderr.String())
	modelLabel := strings.TrimSpace(assignment.ModelOverride)
	if modelLabel == "" {
		modelLabel = a.name + "-default"
	}

	res := contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      a.Name(),
		Model:         modelLabel,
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
		res.Error = a.name + " timed out"
	case ctx.Err() != nil:
		res.Status = "cancelled"
		res.Error = ctx.Err().Error()
	case runErr != nil:
		res.Status = "failed"
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = runErr.Error()
		}
		res.Error = fmt.Sprintf("%s failed (exit %d): %s", a.name, exitCode, detail)
	}

	if runErr != nil && exitCode == -1 {
		return res, fmt.Errorf("launching custom harness %q: %w", a.name, runErr)
	}
	return res, nil
}
