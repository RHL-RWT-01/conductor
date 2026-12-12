package review

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

func TestClaudeCLIReviewerParsesEnvelopeJSON(t *testing.T) {
	fakeBin := filepath.Join(t.TempDir(), "claude")
	script := `#!/bin/sh
cat >/dev/null
cat <<'EOF'
{"type":"result","is_error":false,"result":"{\"schema_version\":\"review_report/v1\",\"verdict\":\"approve\",\"summary\":\"All requirements met cleanly\",\"requirements_coverage\":[{\"requirement\":\"Check expiry\",\"status\":\"met\",\"evidence\":\"auth.go:42\"}],\"findings\":[],\"risks\":[],\"recommended_pr_title\":\"Validate JWT expiration\"}","usage":{"input_tokens":600,"output_tokens":150}}
EOF
`
	if err := os.WriteFile(fakeBin, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake claude: %v", err)
	}

	reviewer, err := NewClaudeCLIReviewer(fakeBin)
	if err != nil {
		t.Fatalf("NewClaudeCLIReviewer: %v", err)
	}
	resp, err := reviewer.Review(context.Background(), ReviewRequest{
		TaskID:       "task_99",
		RepoFullName: "acme/api",
		Title:        "Validate JWT exp",
		VerificationReport: contracts.VerificationReport{
			SchemaVersion: contracts.SchemaVerificationReportV1,
			Status:        contracts.VerificationStatusPassed,
		},
		Diff:         "+if exp < now { return ErrExpired }",
		ChangedFiles: []string{"auth.go"},
	})
	if err != nil {
		t.Fatalf("Review: %v", err)
	}
	if resp.Provider != "claude-cli-review" || resp.Report.Verdict != "approve" {
		t.Fatalf("unexpected review response: %+v", resp)
	}
}
