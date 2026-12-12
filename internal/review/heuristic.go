package review

import (
	"context"
	"fmt"
	"strings"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

var _ Reviewer = (*HeuristicReviewer)(nil)

// HeuristicReviewer performs deterministic, offline diff and evidence checks when
// an external LLM reviewer is not configured.
type HeuristicReviewer struct{}

func NewHeuristicReviewer() *HeuristicReviewer {
	return &HeuristicReviewer{}
}

func (h *HeuristicReviewer) Name() string {
	return "heuristic-review"
}

func (h *HeuristicReviewer) Review(ctx context.Context, req ReviewRequest) (ReviewResponse, error) {
	if err := ctx.Err(); err != nil {
		return ReviewResponse{}, err
	}

	findings := []contracts.ReviewFinding{}
	risks := []string{}
	verdict := "approve"

	if len(req.ChangedFiles) == 0 || strings.TrimSpace(req.Diff) == "" {
		verdict = "block"
		findings = append(findings, contracts.ReviewFinding{
			Severity: "high",
			File:     "(workspace)",
			Message:  "No code changes were produced against the base commit.",
		})
	}

	if req.VerificationReport.Status != contracts.VerificationStatusPassed {
		verdict = "block"
		findings = append(findings, contracts.ReviewFinding{
			Severity: "high",
			File:     "(verification)",
			Message:  fmt.Sprintf("Verification status is %q; expected passed.", req.VerificationReport.Status),
		})
	}

	if len(req.VerificationReport.KnownLimitations) > 0 {
		if verdict == "approve" {
			verdict = "approve_with_notes"
		}
		risks = append(risks, req.VerificationReport.KnownLimitations...)
	}

	if req.VerificationReport.DiffStats != nil && req.VerificationReport.DiffStats.FilesChanged > 25 {
		if verdict == "approve" {
			verdict = "approve_with_notes"
		}
		findings = append(findings, contracts.ReviewFinding{
			Severity: "medium",
			File:     "(diff)",
			Message:  fmt.Sprintf("Large diff spans %d files; verify scope matches the approved plan.", req.VerificationReport.DiffStats.FilesChanged),
		})
	}

	coverage := make([]contracts.RequirementCoverage, 0, len(req.Plan.Requirements))
	for _, r := range req.Plan.Requirements {
		status := "met"
		evidence := fmt.Sprintf("Modified %d file(s); verification status=%s", len(req.ChangedFiles), req.VerificationReport.Status)
		if verdict == "block" {
			status = "missing"
		}
		coverage = append(coverage, contracts.RequirementCoverage{
			Requirement: r,
			Status:      status,
			Evidence:    evidence,
		})
	}

	summary := fmt.Sprintf(
		"Deterministic review inspected %d changed file(s) with verification status %q.",
		len(req.ChangedFiles),
		req.VerificationReport.Status,
	)

	report := contracts.ReviewReport{
		SchemaVersion:        contracts.SchemaReviewReportV1,
		Verdict:              verdict,
		Summary:              summary,
		RequirementsCoverage: coverage,
		Findings:             findings,
		Risks:                risks,
		RecommendedPRTitle:   req.Title,
	}
	normalizeReviewReport(&report, req.Title)
	if err := report.Validate(); err != nil {
		return ReviewResponse{}, err
	}

	return ReviewResponse{
		Report:   report,
		Provider: h.Name(),
		Model:    "deterministic-v1",
	}, nil
}
