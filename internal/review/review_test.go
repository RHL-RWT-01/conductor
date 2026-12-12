package review

import (
	"context"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

func TestHeuristicReviewerApprovesValidDiffAndBlocksEmptyDiff(t *testing.T) {
	rev := NewHeuristicReviewer()

	okResp, err := rev.Review(context.Background(), ReviewRequest{
		TaskID:       "task_1",
		RepoFullName: "acme/app",
		Title:        "Fix nil check",
		Plan: contracts.ImplementationPlan{
			Requirements: []string{"Guard nil pointer"},
		},
		VerificationReport: contracts.VerificationReport{
			SchemaVersion:    contracts.SchemaVerificationReportV1,
			Status:           contracts.VerificationStatusPassed,
			KnownLimitations: []string{"security-scan is not configured"},
		},
		Diff:         "diff --git a/main.go b/main.go\n+if x == nil { return }\n",
		ChangedFiles: []string{"main.go"},
	})
	if err != nil {
		t.Fatalf("Review ok: %v", err)
	}
	if okResp.Report.Verdict != "approve_with_notes" {
		t.Fatalf("verdict = %q, want approve_with_notes", okResp.Report.Verdict)
	}

	emptyResp, err := rev.Review(context.Background(), ReviewRequest{
		TaskID:       "task_2",
		RepoFullName: "acme/app",
		Title:        "Empty diff",
		VerificationReport: contracts.VerificationReport{
			SchemaVersion: contracts.SchemaVerificationReportV1,
			Status:        contracts.VerificationStatusPassed,
		},
		Diff:         "",
		ChangedFiles: []string{},
	})
	if err != nil {
		t.Fatalf("Review empty: %v", err)
	}
	if emptyResp.Report.Verdict != "block" {
		t.Fatalf("empty diff verdict = %q, want block", emptyResp.Report.Verdict)
	}
}
