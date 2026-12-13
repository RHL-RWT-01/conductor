package eval

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

type evalFakeAgent struct {
	writeFile string
	content   string
	cost      float64
}

func (f *evalFakeAgent) Name() string { return "eval-fake" }
func (f *evalFakeAgent) Capabilities() contracts.AgentCapabilities {
	return contracts.AgentCapabilities{}
}
func (f *evalFakeAgent) Inspect(_ context.Context, _ contracts.TaskAssignment) (contracts.AgentResult, error) {
	return contracts.AgentResult{SchemaVersion: contracts.SchemaAgentResultV1, Provider: f.Name(), Status: "completed"}, nil
}
func (f *evalFakeAgent) Execute(_ context.Context, assignment contracts.TaskAssignment) (contracts.AgentResult, error) {
	if f.writeFile != "" {
		_ = os.WriteFile(filepath.Join(assignment.WorkspacePath, f.writeFile), []byte(f.content), 0o644)
	}
	return contracts.AgentResult{
		SchemaVersion: contracts.SchemaAgentResultV1,
		Provider:      f.Name(),
		Model:         "fake-model",
		Status:        "completed",
		Usage:         contracts.AgentUsage{InputTokens: 200, OutputTokens: 100, EstimatedCostUSD: f.cost},
	}, nil
}

func TestEvalRunnerComparesHarnesses(t *testing.T) {
	repoDir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		cmd.Env = append(os.Environ(),
			"GIT_CONFIG_GLOBAL=/dev/null",
			"GIT_AUTHOR_NAME=test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}
	runGit("init")
	_ = os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("hello\n"), 0o644)
	runGit("add", ".")
	runGit("commit", "-m", "init")

	runner := &Runner{
		Harnesses: map[string]contracts.Agent{
			"good-harness": &evalFakeAgent{writeFile: "RESULT.txt", content: "PASS\n", cost: 0.05},
			"bad-harness":  &evalFakeAgent{writeFile: "RESULT.txt", content: "NOPE\n", cost: 0.02},
		},
	}

	suite := Suite{
		Name: "smoke-eval",
		Cases: []Case{{
			ID:            "c1",
			RepoPath:      repoDir,
			Title:         "Create RESULT.txt with PASS",
			Description:   "Write PASS into RESULT.txt",
			VerifyCommand: "grep -q PASS RESULT.txt",
		}},
	}

	report, err := runner.Run(context.Background(), suite, []string{"good-harness", "bad-harness"})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(report.Summaries) != 2 {
		t.Fatalf("expected 2 summaries, got %d", len(report.Summaries))
	}
	if report.Summaries[0].PassRate != 1.0 || report.Summaries[1].PassRate != 0.0 {
		t.Fatalf("unexpected pass rates: %+v", report.Summaries)
	}
}
