package verify

import (
	"context"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/artifacts"
	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

type fakeSandbox struct {
	bootstrapOut contracts.ExecOutput
	resultsByCmd map[string]contracts.ExecOutput
	seenNetworks map[string]string
}

func (f *fakeSandbox) Bootstrap(
	_ context.Context,
	cfg contracts.SandboxConfig,
	_ []string,
) (contracts.ExecOutput, error) {
	f.seenNetworks["bootstrap"] = cfg.NetworkMode
	return f.bootstrapOut, nil
}

func (f *fakeSandbox) RunCommand(
	_ context.Context,
	cfg contracts.SandboxConfig,
	cmd contracts.CommandSpec,
) (contracts.ExecOutput, error) {
	f.seenNetworks[cmd.Name] = cfg.NetworkMode
	return f.resultsByCmd[cmd.Name], nil
}

func TestRunnerProducesStructuredEvidenceAndOfflineChecks(t *testing.T) {
	artStore, err := artifacts.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewLocalStore: %v", err)
	}

	sb := &fakeSandbox{
		bootstrapOut: contracts.ExecOutput{ExitCode: 0, Stdout: "deps installed", DurationMS: 50},
		resultsByCmd: map[string]contracts.ExecOutput{
			"unit-tests": {ExitCode: 0, Stdout: "ok ./... 0.2s", DurationMS: 200},
			"build":      {ExitCode: 0, Stdout: "", DurationMS: 100},
		},
		seenNetworks: map[string]string{},
	}

	runner := NewRunner(sb, artStore)
	report, err := runner.Run(context.Background(), RunRequest{
		ArtifactPrefix: "wfr_test",
		WorkspaceDir:   "/tmp/ws",
		HeadSHA:        "deadbeef",
		Profile: contracts.RepoProfile{
			SchemaVersion:         contracts.SchemaRepoProfileV1,
			SuggestedSandboxImage: "factory-sandbox-go:latest",
			BootstrapCommands:     []string{"go mod download"},
			Checks: []contracts.CheckSpec{
				{Kind: "unit-tests", Command: "go test ./...", Configured: true},
				{Kind: "lint", Command: "", Configured: false},
				{Kind: "build", Command: "go build ./...", Configured: true},
			},
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if report.Status != contracts.VerificationStatusPassed {
		t.Fatalf("status = %q, want passed", report.Status)
	}
	if sb.seenNetworks["bootstrap"] != "bridge" {
		t.Fatalf("bootstrap network = %q, want bridge", sb.seenNetworks["bootstrap"])
	}
	if sb.seenNetworks["unit-tests"] != "none" {
		t.Fatalf("unit-tests network = %q, want none", sb.seenNetworks["unit-tests"])
	}

	// Verify not_configured check is preserved distinctly and recorded in known_limitations.
	foundNotConfigured := false
	for _, c := range report.Checks {
		if c.Kind == "lint" && c.Status == contracts.CheckStatusNotConfigured {
			foundNotConfigured = true
		}
		if c.Kind == "unit-tests" && c.LogURI == "" {
			t.Fatal("expected persisted log URI for unit-tests")
		}
	}
	if !foundNotConfigured {
		t.Fatalf("expected lint check to have status not_configured: %+v", report.Checks)
	}
	if len(report.KnownLimitations) == 0 {
		t.Fatal("expected known_limitations to note unconfigured checks")
	}
}

func TestRunnerMarksFailedCheck(t *testing.T) {
	sb := &fakeSandbox{
		resultsByCmd: map[string]contracts.ExecOutput{
			"unit-tests": {ExitCode: 1, Stderr: "FAIL TestFoo", DurationMS: 120},
		},
		seenNetworks: map[string]string{},
	}

	runner := NewRunner(sb, nil)
	report, err := runner.Run(context.Background(), RunRequest{
		ArtifactPrefix: "wfr_fail",
		WorkspaceDir:   "/tmp/ws",
		HeadSHA:        "abc123",
		SkipBootstrap:  true,
		Profile: contracts.RepoProfile{
			SchemaVersion:         contracts.SchemaRepoProfileV1,
			SuggestedSandboxImage: "factory-sandbox-go:latest",
			Checks: []contracts.CheckSpec{
				{Kind: "unit-tests", Command: "go test ./...", Configured: true},
			},
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if report.Status != contracts.VerificationStatusFailed {
		t.Fatalf("status = %q, want failed", report.Status)
	}
}
