package triggers

import (
	"context"
	"testing"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/store"
)

func TestHMACVerification(t *testing.T) {
	secret := GenerateWebhookSecret()
	body := []byte(`{"event":"test"}`)
	sig := ComputeHMACSHA256(secret, body)

	if !VerifyHMACSHA256(secret, body, sig) {
		t.Fatal("expected valid HMAC signature to verify")
	}
	if VerifyHMACSHA256(secret, []byte(`{"event":"tampered"}`), sig) {
		t.Fatal("expected tampered payload to fail verification")
	}
	if VerifyHMACSHA256(secret, body, "sha256=deadbeef") {
		t.Fatal("expected wrong signature to fail verification")
	}
}

func TestProcessorDedupeRecursionBudgetAndSchedule(t *testing.T) {
	ctx := context.Background()
	mem := store.NewMemoryStore()
	eng := engine.New(mem)

	proj, _ := mem.EnsureDefaultProject(ctx)
	repoRec, _ := mem.UpsertRepository(ctx, domain.Repository{
		ProjectID: proj.ID, Owner: "acme", Name: "api", FullName: "acme/api",
		CloneURL: "https://github.com/acme/api.git", DefaultBranch: "main",
	})

	rule, err := mem.CreateTriggerRule(ctx, domain.TriggerRule{
		RepositoryID:      repoRec.ID,
		Name:              "Sentry Auto Fix",
		Source:            domain.TriggerSourceSentry,
		Enabled:           true,
		WebhookSecret:     GenerateWebhookSecret(),
		AutonomyMode:      domain.AutonomyAutoDraftPR,
		CooldownSeconds:   3600,
		MaxRecursionDepth: 2,
		Priority:          10,
	})
	if err != nil {
		t.Fatalf("CreateTriggerRule: %v", err)
	}

	proc := &Processor{
		Store:             mem,
		Engine:            eng,
		DailyBudgetCapUSD: 5.0,
	}

	sentryPayload := []byte(`{
		"data": {
			"issue": {
				"id": "99123",
				"title": "Nil pointer dereference in HandleCheckout",
				"culprit": "internal/checkout/handler.go",
				"level": "error",
				"permalink": "https://sentry.io/issues/99123"
			}
		}
	}`)

	parsed, err := ParseSentryEvent(sentryPayload)
	if err != nil {
		t.Fatalf("ParseSentryEvent: %v", err)
	}

	// 1. First delivery creates autonomous task.
	out1, err := proc.ProcessRule(ctx, rule, parsed, sentryPayload)
	if err != nil || out1.Event.Status != domain.TriggerEventAccepted || out1.Task == nil {
		t.Fatalf("first trigger = (%+v, %v), want accepted", out1, err)
	}
	if out1.Task.AutonomyMode != domain.AutonomyAutoDraftPR {
		t.Fatalf("autonomy_mode = %q, want auto_draft_pr", out1.Task.AutonomyMode)
	}

	// 2. Second identical alert within cooldown is deduplicated!
	out2, err := proc.ProcessRule(ctx, rule, parsed, sentryPayload)
	if err != nil || out2.Event.Status != domain.TriggerEventDeduplicated {
		t.Fatalf("duplicate trigger = (%+v, %v), want deduplicated", out2, err)
	}

	// 3. Recursion depth above cap is blocked!
	deepEvent := parsed
	deepEvent.DedupeKey = "sentry:deep"
	deepEvent.RecursionDepth = 3
	out3, err := proc.ProcessRule(ctx, rule, deepEvent, sentryPayload)
	if err != nil || out3.Event.Status != domain.TriggerEventBlockedRecursion {
		t.Fatalf("deep recursion = (%+v, %v), want blocked_recursion", out3, err)
	}

	// 4. Exceeding daily spend cap blocks further autonomous triggers!
	_, _ = mem.UpsertAgentRun(ctx, domain.AgentRun{
		IdempotencyKey:   "spend-test-1",
		TaskID:           out1.Task.ID,
		Phase:            "implement",
		Provider:         "claude",
		Status:           "completed",
		EstimatedCostUSD: 6.50,
	})
	freshEvent := parsed
	freshEvent.DedupeKey = "sentry:new-error"
	out4, err := proc.ProcessRule(ctx, rule, freshEvent, sentryPayload)
	if err != nil || out4.Event.Status != domain.TriggerEventBlockedBudget {
		t.Fatalf("over-budget trigger = (%+v, %v), want blocked_budget", out4, err)
	}
}

func TestGitHubParsersAndScheduledRule(t *testing.T) {
	// GitHub labeled issue
	ghBody := []byte(`{
		"action": "labeled",
		"repository": {"full_name": "acme/api"},
		"label": {"name": "factory:auto"},
		"issue": {"number": 17, "title": "Fix race condition", "body": "Details"}
	}`)
	ev, err := ParseGitHubEvent("issues", ghBody, domain.TriggerFilter{Labels: []string{"factory:auto"}})
	if err != nil || ev.Action != ActionCreateTask || ev.IssueNumber != 17 {
		t.Fatalf("ParseGitHubEvent(issues) = (%+v, %v)", ev, err)
	}

	// GitHub comment approval command
	commentBody := []byte(`{
		"action": "created",
		"repository": {"full_name": "acme/api"},
		"sender": {"login": "rahul"},
		"comment": {"id": 555, "body": "/factory approve task_abc123 looks great"}
	}`)
	cev, err := ParseGitHubEvent("issue_comment", commentBody, domain.TriggerFilter{CommandPrefix: "/factory"})
	if err != nil || cev.Action != ActionApprovePlan || cev.TaskID != "task_abc123" || cev.Reviewer != "rahul" {
		t.Fatalf("ParseGitHubEvent(comment approve) = (%+v, %v)", cev, err)
	}

	// Custom webhook dot-path extraction
	customBody := []byte(`{"alert":{"name":"High 5xx rate","details":"checkout returning 502","fingerprint":"fp-77"}}`)
	custEv, err := ParseCustomEvent(customBody, domain.TriggerFilter{
		TitlePath:       "alert.name",
		DescriptionPath: "alert.details",
		DedupeKeyPath:   "alert.fingerprint",
	})
	if err != nil || custEv.Action != ActionCreateTask || custEv.Title != "High 5xx rate" || custEv.DedupeKey != "custom:fp-77" {
		t.Fatalf("ParseCustomEvent = (%+v, %v)", custEv, err)
	}

	// Scheduled trigger tick
	ctx := context.Background()
	mem := store.NewMemoryStore()
	eng := engine.New(mem)
	proj, _ := mem.EnsureDefaultProject(ctx)
	repoRec, _ := mem.UpsertRepository(ctx, domain.Repository{
		ProjectID: proj.ID, Owner: "acme", Name: "api", FullName: "acme/api",
		CloneURL: "https://github.com/acme/api.git", DefaultBranch: "main",
	})
	_, _ = mem.CreateTriggerRule(ctx, domain.TriggerRule{
		RepositoryID: repoRec.ID,
		Name:         "Weekly audit",
		Source:       domain.TriggerSourceSchedule,
		Enabled:      true,
		AutonomyMode: domain.AutonomyRequirePlanApproval,
		Filter: domain.TriggerFilter{
			IntervalMinutes:   60,
			PromptTitle:       "Check flaky tests",
			PromptDescription: "Audit test suite stability",
		},
	})

	sched := &Scheduler{
		Store:     mem,
		Processor: &Processor{Store: mem, Engine: eng},
	}
	now := time.Now().UTC()
	fired, err := sched.TickOnce(ctx, now)
	if err != nil || fired != 1 {
		t.Fatalf("TickOnce #1 = (%d, %v), want 1", fired, err)
	}
	// Second tick 1 minute later must not re-fire (interval is 60m).
	fired2, err := sched.TickOnce(ctx, now.Add(time.Minute))
	if err != nil || fired2 != 0 {
		t.Fatalf("TickOnce #2 = (%d, %v), want 0", fired2, err)
	}
}
