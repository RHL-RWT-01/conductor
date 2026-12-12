package review

import (
	"context"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

// ReviewRequest carries ONLY independent artifacts (never the implementer's conversation history).
type ReviewRequest struct {
	TaskID             string
	WorkflowRunID      string
	RepoFullName       string
	Title              string
	Description        string
	WorkspacePath      string
	ProviderOverride   string
	ModelOverride      string
	Plan               contracts.ImplementationPlan
	VerificationReport contracts.VerificationReport
	Diff               string
	DiffTruncated      bool
	ChangedFiles       []string
	LogSink            func(stream, level, line string)
}

type ReviewResponse struct {
	Report       contracts.ReviewReport
	Provider     string
	Model        string
	InputTokens  int64
	OutputTokens int64
}

// Reviewer performs an independent, read-only diff and evidence review prior to Draft PR creation.
type Reviewer interface {
	Name() string
	Review(ctx context.Context, req ReviewRequest) (ReviewResponse, error)
}

func normalizeReviewReport(r *contracts.ReviewReport, fallbackTitle string) {
	r.SchemaVersion = contracts.SchemaReviewReportV1
	if r.RequirementsCoverage == nil {
		r.RequirementsCoverage = []contracts.RequirementCoverage{}
	}
	if r.Findings == nil {
		r.Findings = []contracts.ReviewFinding{}
	}
	if r.Risks == nil {
		r.Risks = []string{}
	}
	if r.RecommendedPRTitle == "" {
		r.RecommendedPRTitle = fallbackTitle
	}
}
