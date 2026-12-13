package planning

import (
	"context"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
)

// PlanRequest carries deterministic repository context and issue details into a Planner.
type PlanRequest struct {
	TaskID           string
	WorkflowRunID    string
	RepoFullName     string
	Title            string
	Description      string
	WorkspacePath    string
	ProviderOverride string
	ModelOverride    string
	PreviousPlan     *contracts.ImplementationPlan
	RevisionFeedback string
	RepoInstructions string
	Profile          contracts.RepoProfile
	Context          repo.RepoContext
	LogSink          func(stream, level, line string)
}

// PlanResponse holds a validated implementation_plan/v1 plus provider/usage metadata.
type PlanResponse struct {
	Plan         contracts.ImplementationPlan
	Provider     string
	Model        string
	InputTokens  int64
	OutputTokens int64
}

// Planner abstracts how structured implementation plans are produced (Anthropic API, CLI agent, or heuristic).
type Planner interface {
	Name() string
	GeneratePlan(ctx context.Context, req PlanRequest) (PlanResponse, error)
}

func normalizePlan(plan *contracts.ImplementationPlan, taskID string) {
	plan.SchemaVersion = contracts.SchemaImplementationPlanV1
	if plan.TaskID == "" {
		plan.TaskID = taskID
	}
	if plan.Requirements == nil {
		plan.Requirements = []string{}
	}
	if plan.AcceptanceCriteria == nil {
		plan.AcceptanceCriteria = []string{}
	}
	if plan.AffectedFiles == nil {
		plan.AffectedFiles = []contracts.AffectedFile{}
	}
	if plan.Steps == nil {
		plan.Steps = []contracts.PlanStep{}
	}
	for i := range plan.Steps {
		if plan.Steps[i].DependsOn == nil {
			plan.Steps[i].DependsOn = []string{}
		}
	}
	if plan.VerificationPlan == nil {
		plan.VerificationPlan = []string{}
	}
	if plan.Risks == nil {
		plan.Risks = []string{}
	}
	if plan.OutOfScope == nil {
		plan.OutOfScope = []string{}
	}
}
