package agent

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ contracts.Agent = (*LocalClaudeCodeAgent)(nil)

const maxLocalOutputBytes = 4 << 20 // 4 MiB

// FindClaudeBinary locates the user's installed Claude Code CLI binary.
// Checks CLAUDE_BIN first, then PATH, then common macOS/Linux install locations.
func FindClaudeBinary() string {
	if explicit := strings.TrimSpace(os.Getenv("CLAUDE_BIN")); explicit != "" {
		if info, err := os.Stat(explicit); err == nil && !info.IsDir() {
			return explicit
		}
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p
	}

	home, err := os.UserHomeDir()
	candidates := []string{
		"/opt/homebrew/bin/claude",
		"/usr/local/bin/claude",
	}
	if err == nil && home != "" {
		candidates = append([]string{
			filepath.Join(home, ".local", "bin", "claude"),
			filepath.Join(home, ".claude", "local", "claude"),
			filepath.Join(home, ".npm-global", "bin", "claude"),
		}, candidates...)
	}

	for _, c := range candidates {
		if info, statErr := os.Stat(c); statErr == nil && !info.IsDir() {
			return c
		}
	}
	return ""
}

// LocalClaudeCodeAgent executes the host's installed `claude` CLI directly against
// the isolated standalone task clone directory (`assignment.WorkspacePath`).
type LocalClaudeCodeAgent struct {
	binaryPath string
	model      string
	artifacts  contracts.ArtifactStore
}

type LocalClaudeOption func(*LocalClaudeCodeAgent)

func WithLocalClaudeBinary(path string) LocalClaudeOption {
	return func(a *LocalClaudeCodeAgent) {
		if strings.TrimSpace(path) != "" {
			a.binaryPath = strings.TrimSpace(path)
		}
	}
}

func WithLocalClaudeModel(model string) LocalClaudeOption {
	return func(a *LocalClaudeCodeAgent) {
		if strings.TrimSpace(model) != "" {
			a.model = strings.TrimSpace(model)
		}
	}
}

func NewLocalClaudeCodeAgent(
	artStore contracts.ArtifactStore,
	opts ...LocalClaudeOption,
) (*LocalClaudeCodeAgent, error) {
	a := &LocalClaudeCodeAgent{
		binaryPath: FindClaudeBinary(),
		artifacts:  artStore,
	}
	for _, opt := range opts {
		opt(a)
	}
	if a.binaryPath == "" {
		return nil, errors.New("claude CLI binary not found; install Claude Code or set CLAUDE_BIN")
	}
	return a, nil
}

func (a *LocalClaudeCodeAgent) Name() string {
	return "claude-code-local"
}

func (a *LocalClaudeCodeAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{
		SupportsReadOnlyMode: true,
		SupportsJSONStream:   true,
		SupportsCostMetadata: true,
		SupportsCancellation: true,
	}
}

func (a *LocalClaudeCodeAgent) Inspect(
	ctx context.Context,
	assignment contracts.TaskAssignment,
) (contracts.AgentResult, error) {
	assignment.Mode = "inspect"
	return a.run(ctx, assignment, true)
}

func (a *LocalClaudeCodeAgent) Execute(
	ctx context.Context,
	assignment contracts.TaskAssignment,
) (contracts.AgentResult, error) {
	if assignment.Mode == "" {
		assignment.Mode = "implement"
	}
	return a.run(ctx, assignment, false)
}

func (a *LocalClaudeCodeAgent) run(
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

	args := []string{
		"-p",
		"--output-format", "stream-json",
		"--verbose",
	}
	if readOnly {
		args = append(args, "--permission-mode", "plan")
	} else {
		args = append(args,
			"--permission-mode", "acceptEdits",
			"--disallowedTools", "Bash(git push:*)",
		)
	}
	model := a.model
	if strings.TrimSpace(assignment.ModelOverride) != "" {
		model = strings.TrimSpace(assignment.ModelOverride)
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if strings.TrimSpace(assignment.ResumeSessionID) != "" && !readOnly {
		args = append(args, "--resume", strings.TrimSpace(assignment.ResumeSessionID))
	}
	if assignment.Constraints.MaxTurns > 0 {
		args = append(args, "--max-turns", fmt.Sprintf("%d", assignment.Constraints.MaxTurns))
	}
	if assignment.Constraints.MaxBudgetUSD > 0 {
		args = append(args, "--max-budget-usd", fmt.Sprintf("%.2f", assignment.Constraints.MaxBudgetUSD))
	}

	prompt := buildAgentPrompt(assignment, readOnly)
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(cmdCtx, a.binaryPath, args...)
	cmd.Dir = assignment.WorkspacePath
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Env = filteredHostEnv()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	formattedSink := wrapFormattedLogSink(assignment.LogSink, func(line string) string {
		return formatClaudeStreamLine(line, nil)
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

	execOut := contracts.ExecOutput{
		ExitCode:   exitCode,
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		DurationMS: durationMS,
		TimedOut:   errors.Is(cmdCtx.Err(), context.DeadlineExceeded),
	}

	logURI := a.saveRawLog(ctx, assignment, execOut)

	modelLabel := model
	if modelLabel == "" {
		modelLabel = "claude-cli-default"
	}

	res := parseClaudeOutput(execOut, a.Name(), modelLabel, logURI)
	switch {
	case execOut.TimedOut:
		res.Status = "timed_out"
		res.Error = "local claude CLI timed out"
	case ctx.Err() != nil:
		res.Status = "cancelled"
		res.Error = ctx.Err().Error()
	case runErr != nil && res.Status == "completed":
		res.Status = "failed"
		detail := strings.TrimSpace(execOut.Stderr)
		if detail == "" {
			detail = runErr.Error()
		}
		res.Error = fmt.Sprintf("claude CLI failed (exit %d): %s", exitCode, detail)
	}

	if runErr != nil && exitCode == -1 {
		return res, fmt.Errorf("launching claude CLI %q: %w", a.binaryPath, runErr)
	}
	return res, nil
}

func (a *LocalClaudeCodeAgent) saveRawLog(
	ctx context.Context,
	assignment contracts.TaskAssignment,
	out contracts.ExecOutput,
) string {
	if a.artifacts == nil {
		return ""
	}
	key := fmt.Sprintf("tasks/%s/%s-%s-local-attempt-%d.log",
		assignment.TaskID, assignment.WorkflowRunID, assignment.Mode, assignment.Attempt)
	payload := fmt.Sprintf("=== STDOUT ===\n%s\n=== STDERR ===\n%s\n", out.Stdout, out.Stderr)
	uri, err := a.artifacts.Put(ctx, key, []byte(payload), "text/plain")
	if err != nil {
		return ""
	}
	return uri
}

// filteredHostEnv strips nested-session markers so claude CLI works reliably
// even if factory-worker was launched from inside a Claude Code terminal.
func filteredHostEnv() []string {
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

type limitedWriter struct {
	buf   *bytes.Buffer
	limit int
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	orig := len(p)
	rem := w.limit - w.buf.Len()
	if rem <= 0 {
		return orig, nil
	}
	if len(p) > rem {
		p = p[:rem]
	}
	_, _ = w.buf.Write(p)
	return orig, nil
}
