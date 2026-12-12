package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ contracts.Agent = (*StubAgent)(nil)

// StubAgent is a deterministic local/test Agent adapter that applies an optional hook
// (or writes a traceable marker file) without calling external LLM APIs.
type StubAgent struct {
	OnExecute func(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error)
}

func NewStubAgent(fn func(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error)) *StubAgent {
	return &StubAgent{OnExecute: fn}
}

func (s *StubAgent) Name() string {
	return "stub"
}

func (s *StubAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{
		SupportsReadOnlyMode: true,
		SupportsJSONStream:   false,
		SupportsCostMetadata: true,
		SupportsCancellation: true,
	}
}

func (s *StubAgent) Inspect(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if err := ctx.Err(); err != nil {
		return contracts.AgentResult{}, err
	}
	return contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      s.Name(),
		Model:         "stub-v1",
		Status:        "completed",
		Summary:       fmt.Sprintf("Inspected task %s", assignment.TaskID),
		ChangedFiles:  []string{},
		Commits:       []string{},
	}, nil
}

func (s *StubAgent) Execute(ctx context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if err := ctx.Err(); err != nil {
		return contracts.AgentResult{}, err
	}
	if s.OnExecute != nil {
		return s.OnExecute(ctx, assignment)
	}

	markerPath := filepath.Join(assignment.WorkspacePath, ".factory-stub-run.txt")
	content := fmt.Sprintf("task=%s mode=%s attempt=%d\n", assignment.TaskID, assignment.Mode, assignment.Attempt)
	if err := os.WriteFile(markerPath, []byte(content), 0o644); err != nil {
		return contracts.AgentResult{}, err
	}

	return contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      s.Name(),
		Model:         "stub-v1",
		Status:        "completed",
		Summary:       fmt.Sprintf("Applied stub edit for %s (attempt %d)", assignment.TaskID, assignment.Attempt),
		ChangedFiles:  []string{".factory-stub-run.txt"},
		Commits:       []string{},
		Usage: contracts.AgentUsage{
			InputTokens:      100,
			OutputTokens:     50,
			EstimatedCostUSD: 0.001,
			DurationMS:       15,
		},
	}, nil
}
