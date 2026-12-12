package triggers

import (
	"context"
	"testing"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

func TestPRReviewFeedbackLoopAndBotGuard(t *testing.T) {
	st := store.NewMemoryStore()
	eng := engine.New(st)
	proc := &Processor{Store: st, Engine: eng}

	repo, _ := st.UpsertRepository(context.Background(), domain.Repository{
		ProjectID:            "proj_1",
		Owner:                "acme",
		Name:                 "api",
		FullName:             "acme/api",
		CloneURL:             "https://github.com/acme/api.git",
		DefaultBranch:        "main",
		DefaultAgentProvider: "codex-cli",
		DefaultAgentModel:    "gpt-5-codex",
	})
	parentTask, _ := st.CreateTask(context.Background(), domain.Task{
		RepositoryID:   repo.ID,
		Title:          "Initial feature",
		Status:         domain.TaskPRCreated,
		BranchName:     "factory/initial-feature",
		RecursionDepth: 0,
	})
	_, _ = st.UpsertPullRequest(context.Background(), domain.PullRequestRecord{
		IdempotencyKey: "wfr_1:pr:1",
		RepositoryID:   repo.ID,
		TaskID:         parentTask.ID,
		PRNumber:       77,
		URL:            "https://github.com/acme/api/pull/77",
		HeadBranch:     "factory/initial-feature",
		BaseBranch:     "main",
		HeadSHA:        "11111111",
		State:          "open",
		Draft:          true,
	})

	rule, _ := st.CreateTriggerRule(context.Background(), domain.TriggerRule{
		RepositoryID:      repo.ID,
		Name:              "PR Review Auto-Responder",
		Source:            domain.TriggerSourceGitHub,
		Enabled:           true,
		AutonomyMode:      domain.AutonomyAutoDraftPR,
		CooldownSeconds:   60,
		MaxRecursionDepth: 2,
	})

	// 1. Bot review comment must be ignored to avoid infinite self-loops.
	botPayload := []byte(`{
		"action": "created",
		"repository": {"full_name": "acme/api"},
		"sender": {"login": "conductor[bot]", "type": "Bot"},
		"pull_request": {"number": 77, "title": "Initial feature", "head": {"ref": "factory/initial-feature"}},
		"comment": {"id": 9001, "path": "main.go", "body": "automated update"}
	}`)
	parsedBot, err := ParseGitHubEvent("pull_request_review_comment", botPayload, rule.Filter)
	if err != nil {
		t.Fatalf("ParseGitHubEvent bot: %v", err)
	}
	if parsedBot.Action != ActionIgnore {
		t.Fatalf("expected bot review comment to be ignored, got %s", parsedBot.Action)
	}

	// 2. Human inline review comment should enqueue a follow-up task targeting PR #77's branch & repo routing.
	humanPayload := []byte(`{
		"action": "created",
		"repository": {"full_name": "acme/api"},
		"sender": {"login": "rahul", "type": "User"},
		"pull_request": {"number": 77, "title": "Initial feature", "head": {"ref": "factory/initial-feature"}},
		"comment": {"id": 9002, "path": "internal/handler.go", "body": "Please handle nil context gracefully.", "diff_hunk": "@@ -10,3 +10,5 @@"}
	}`)
	parsedHuman, err := ParseGitHubEvent("pull_request_review_comment", humanPayload, rule.Filter)
	if err != nil {
		t.Fatalf("ParseGitHubEvent human: %v", err)
	}
	if parsedHuman.Action != ActionCreateTask || parsedHuman.PRNumber != 77 || parsedHuman.HeadBranch != "factory/initial-feature" {
		t.Fatalf("unexpected parsed human comment: %+v", parsedHuman)
	}

	outcome, err := proc.ProcessRule(context.Background(), rule, parsedHuman, humanPayload)
	if err != nil {
		t.Fatalf("ProcessRule: %v", err)
	}
	if outcome.Event.Status != domain.TriggerEventAccepted || outcome.Task == nil {
		t.Fatalf("expected accepted follow-up task, got %+v", outcome)
	}
	if outcome.Task.PRNumber != 77 || outcome.Task.ParentTaskID != parentTask.ID || outcome.Task.BranchName != "factory/initial-feature" {
		t.Fatalf("expected follow-up lineage on PR #77, got %+v", outcome.Task)
	}
	if outcome.Task.AgentProvider != "codex-cli" || outcome.Task.AgentModel != "gpt-5-codex" {
		t.Fatalf("expected repo default agent routing to propagate, got provider=%q model=%q", outcome.Task.AgentProvider, outcome.Task.AgentModel)
	}
	if outcome.Task.RecursionDepth != 1 {
		t.Fatalf("expected recursion_depth=1, got %d", outcome.Task.RecursionDepth)
	}
}
