package contracts

import (
	"testing"
	"time"
)

func TestRepoProfileValidate(t *testing.T) {
	valid := RepoProfile{
		SchemaVersion:         SchemaRepoProfileV1,
		DefaultBranch:         "main",
		HeadSHA:               "abc123",
		Languages:             []LanguageInfo{{Name: "go", Version: "1.24", Primary: true}},
		PackageManagers:       []string{"go-modules"},
		Frameworks:            []string{},
		SuggestedSandboxImage: "factory-sandbox-go:latest",
		BootstrapCommands:     []string{"go mod download"},
		Checks: []CheckSpec{
			{Kind: "unit-tests", Command: "go test ./...", Configured: true},
			{Kind: "lint", Command: "", Configured: false},
		},
		TopLevelDirs: []string{"cmd", "internal"},
		DetectedAt:   time.Now().UTC(),
	}

	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid RepoProfile, got error: %v", err)
	}

	badSchema := valid
	badSchema.SchemaVersion = "repo_profile/v99"
	if err := badSchema.Validate(); err == nil {
		t.Fatal("expected error for invalid schema_version")
	}

	badCheck := valid
	badCheck.Checks = []CheckSpec{{Kind: "unit-tests", Command: "", Configured: true}}
	if err := badCheck.Validate(); err == nil {
		t.Fatal("expected error for configured check with empty command")
	}
}

func TestVerificationReportValidate(t *testing.T) {
	exitZero := 0
	valid := VerificationReport{
		SchemaVersion: SchemaVerificationReportV1,
		Status:        VerificationStatusPassed,
		HeadSHA:       "abc123",
		DurationMS:    1200,
		Checks: []CheckResult{
			{
				Kind:       "unit-tests",
				Command:    "go test ./...",
				Status:     CheckStatusPassed,
				ExitCode:   &exitZero,
				DurationMS: 1000,
				Summary:    "passed",
			},
			{
				Kind:    "lint",
				Status:  CheckStatusNotConfigured,
				Summary: "not configured",
			},
		},
		KnownLimitations: []string{"lint not configured"},
	}

	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid VerificationReport, got error: %v", err)
	}

	invalidStatus := valid
	invalidStatus.Status = "maybe"
	if err := invalidStatus.Validate(); err == nil {
		t.Fatal("expected error for invalid verification status")
	}
}

func TestImplementationPlanValidate(t *testing.T) {
	valid := ImplementationPlan{
		SchemaVersion: SchemaImplementationPlanV1,
		TaskID:        "task_123",
		Summary:       "Fix nil pointer in client",
		Steps: []PlanStep{
			{ID: "step-1", Title: "Add guard", Details: "Check nil before deref", DependsOn: []string{}},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("expected valid plan, got %v", err)
	}

	noSteps := valid
	noSteps.Steps = []PlanStep{}
	if err := noSteps.Validate(); err == nil {
		t.Fatal("expected error when steps is empty")
	}
}
