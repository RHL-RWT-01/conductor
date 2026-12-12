package triggers

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/notify"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/workflow"
)

// Processor evaluates normalized webhook/schedule events against trigger rules,
// enforces deduplication, recursion-depth, and daily spend circuit breakers,
// and enqueues durable workflow tasks (or delivers human plan-approval signals).
type Processor struct {
	Store             store.Store
	Engine            *engine.Engine
	Notifier          notify.Notifier
	DailyBudgetCapUSD float64 // <= 0 disables daily budget cap
	Logger            *slog.Logger
}

type ProcessOutcome struct {
	Event         domain.TriggerEvent `json:"event"`
	Task          *domain.Task        `json:"task,omitempty"`
	WorkflowRunID string              `json:"workflow_run_id,omitempty"`
}

func (p *Processor) BudgetStatus(ctx context.Context) (domain.BudgetStatus, error) {
	since := time.Now().UTC().Add(-24 * time.Hour)
	spend, err := p.Store.GetSpendSince(ctx, since)
	if err != nil {
		return domain.BudgetStatus{}, err
	}
	exceeded := p.DailyBudgetCapUSD > 0 && spend >= p.DailyBudgetCapUSD
	return domain.BudgetStatus{
		DailySpendUSD:     spend,
		DailyBudgetCapUSD: p.DailyBudgetCapUSD,
		BudgetExceeded:    exceeded,
	}, nil
}

// ProcessRule evaluates one parsed event against one matched TriggerRule.
func (p *Processor) ProcessRule(
	ctx context.Context,
	rule domain.TriggerRule,
	parsed ParsedEvent,
	rawPayload []byte,
) (ProcessOutcome, error) {
	if !rule.Enabled {
		ev, _ := p.Store.RecordTriggerEvent(ctx, domain.TriggerEvent{
			TriggerRuleID: rule.ID,
			RepositoryID:  rule.RepositoryID,
			Source:        rule.Source,
			EventType:     parsed.EventType,
			DedupeKey:     parsed.DedupeKey,
			Status:        domain.TriggerEventIgnored,
			Reason:        "trigger rule is disabled",
			PayloadJSON:   rawPayload,
		})
		return ProcessOutcome{Event: ev}, nil
	}

	if parsed.Action == ActionIgnore {
		ev, _ := p.Store.RecordTriggerEvent(ctx, domain.TriggerEvent{
			TriggerRuleID: rule.ID,
			RepositoryID:  rule.RepositoryID,
			Source:        rule.Source,
			EventType:     parsed.EventType,
			DedupeKey:     parsed.DedupeKey,
			Status:        domain.TriggerEventIgnored,
			Reason:        parsed.IgnoreReason,
			PayloadJSON:   rawPayload,
		})
		return ProcessOutcome{Event: ev}, nil
	}

	// Bi-directional GitHub comment commands: /factory approve <task-id> | /factory reject <task-id>
	if parsed.Action == ActionApprovePlan || parsed.Action == ActionRejectPlan {
		return p.handlePlanDecisionCommand(ctx, rule, parsed, rawPayload)
	}

	// If this event targets an existing PR (e.g. pull_request_review feedback loop),
	// resolve parent task lineage and increment recursion depth before checking the depth guard.
	parentTaskID := ""
	branchName := parsed.HeadBranch
	effectiveDepth := parsed.RecursionDepth
	if parsed.PRNumber > 0 {
		if existingPR, err := p.Store.GetPullRequestByNumber(ctx, rule.RepositoryID, parsed.PRNumber); err == nil {
			parentTaskID = existingPR.TaskID
			if branchName == "" {
				branchName = existingPR.HeadBranch
			}
			if parentTask, err := p.Store.GetTask(ctx, existingPR.TaskID); err == nil {
				if parentTask.RecursionDepth+1 > effectiveDepth {
					effectiveDepth = parentTask.RecursionDepth + 1
				}
			}
		}
	}

	// Circuit breaker 1: recursion depth guard.
	maxDepth := rule.MaxRecursionDepth
	if maxDepth <= 0 {
		maxDepth = 2
	}
	if effectiveDepth > maxDepth {
		ev, _ := p.Store.RecordTriggerEvent(ctx, domain.TriggerEvent{
			TriggerRuleID: rule.ID,
			RepositoryID:  rule.RepositoryID,
			Source:        rule.Source,
			EventType:     parsed.EventType,
			DedupeKey:     parsed.DedupeKey,
			Status:        domain.TriggerEventBlockedRecursion,
			Reason:        fmt.Sprintf("recursion depth %d exceeds limit %d", effectiveDepth, maxDepth),
			PayloadJSON:   rawPayload,
		})
		return ProcessOutcome{Event: ev}, nil
	}

	// Circuit breaker 2: daily spend budget cap.
	if p.DailyBudgetCapUSD > 0 {
		budget, err := p.BudgetStatus(ctx)
		if err == nil && budget.BudgetExceeded {
			reason := fmt.Sprintf(
				"daily spend $%.4f reached safety cap $%.2f",
				budget.DailySpendUSD,
				budget.DailyBudgetCapUSD,
			)
			ev, _ := p.Store.RecordTriggerEvent(ctx, domain.TriggerEvent{
				TriggerRuleID: rule.ID,
				RepositoryID:  rule.RepositoryID,
				Source:        rule.Source,
				EventType:     parsed.EventType,
				DedupeKey:     parsed.DedupeKey,
				Status:        domain.TriggerEventBlockedBudget,
				Reason:        reason,
				PayloadJSON:   rawPayload,
			})
			p.notify(ctx, notify.Event{
				Kind:    notify.EventBudgetExceeded,
				Title:   "Autonomous Trigger Paused — Budget Cap Reached",
				Message: reason,
			})
			return ProcessOutcome{Event: ev}, nil
		}
	}

	// Circuit breaker 3: deduplication within cooldown window.
	if rule.CooldownSeconds > 0 && parsed.DedupeKey != "" {
		since := time.Now().UTC().Add(-time.Duration(rule.CooldownSeconds) * time.Second)
		dup, err := p.Store.HasRecentAcceptedTriggerEvent(ctx, rule.ID, parsed.DedupeKey, since)
		if err == nil && dup {
			ev, _ := p.Store.RecordTriggerEvent(ctx, domain.TriggerEvent{
				TriggerRuleID: rule.ID,
				RepositoryID:  rule.RepositoryID,
				Source:        rule.Source,
				EventType:     parsed.EventType,
				DedupeKey:     parsed.DedupeKey,
				Status:        domain.TriggerEventDeduplicated,
				Reason:        fmt.Sprintf("duplicate within %ds cooldown window", rule.CooldownSeconds),
				PayloadJSON:   rawPayload,
			})
			return ProcessOutcome{Event: ev}, nil
		}
	}

	repository, err := p.Store.GetRepository(ctx, rule.RepositoryID)
	if err != nil {
		return ProcessOutcome{}, fmt.Errorf("loading repository %s: %w", rule.RepositoryID, err)
	}

	maxRepairs := repository.DefaultMaxRepairs
	if maxRepairs <= 0 {
		maxRepairs = 2
	}
	autonomy := rule.AutonomyMode
	if autonomy == "" {
		autonomy = domain.AutonomyRequirePlanApproval
	}

	task, err := p.Store.CreateTask(ctx, domain.Task{
		RepositoryID:      repository.ID,
		ParentTaskID:      parentTaskID,
		PRNumber:          parsed.PRNumber,
		Title:             parsed.Title,
		Description:       parsed.Description,
		Status:            domain.TaskQueued,
		AutonomyMode:      autonomy,
		OriginTriggerID:   rule.ID,
		RecursionDepth:    effectiveDepth,
		BranchName:        branchName,
		AgentProvider:     repository.DefaultAgentProvider,
		AgentModel:        repository.DefaultAgentModel,
		PlannerModel:      repository.DefaultPlannerModel,
		ReviewerModel:     repository.DefaultReviewerModel,
		Priority:          rule.Priority,
		MaxRepairAttempts: maxRepairs,
	})
	if err != nil {
		return ProcessOutcome{}, fmt.Errorf("creating triggered task: %w", err)
	}

	run, err := p.Engine.Enqueue(
		ctx,
		workflow.KindTaskPipeline,
		workflow.TaskPipelineInput{
			TaskID:      task.ID,
			IssueNumber: parsed.IssueNumber,
		},
		engine.EnqueueOptions{
			RepositoryID: repository.ID,
			TaskID:       task.ID,
			Priority:     rule.Priority,
			MaxAttempts:  3,
		},
	)
	if err != nil {
		return ProcessOutcome{}, fmt.Errorf("enqueueing triggered workflow: %w", err)
	}

	if err := p.Store.AttachTaskWorkflowRun(ctx, task.ID, run.ID); err == nil {
		task.WorkflowRunID = run.ID
	}
	_ = p.Store.MarkTriggerRuleTriggered(ctx, rule.ID, time.Now().UTC())

	ev, err := p.Store.RecordTriggerEvent(ctx, domain.TriggerEvent{
		TriggerRuleID: rule.ID,
		RepositoryID:  repository.ID,
		Source:        rule.Source,
		EventType:     parsed.EventType,
		DedupeKey:     parsed.DedupeKey,
		Status:        domain.TriggerEventAccepted,
		TaskID:        task.ID,
		Reason:        fmt.Sprintf("enqueued task %s (%s)", task.ID, autonomy),
		PayloadJSON:   rawPayload,
	})
	if err != nil {
		return ProcessOutcome{}, err
	}

	return ProcessOutcome{
		Event:         ev,
		Task:          &task,
		WorkflowRunID: run.ID,
	}, nil
}

func (p *Processor) handlePlanDecisionCommand(
	ctx context.Context,
	rule domain.TriggerRule,
	parsed ParsedEvent,
	rawPayload []byte,
) (ProcessOutcome, error) {
	task, err := p.Store.GetTask(ctx, parsed.TaskID)
	if err != nil {
		ev, _ := p.Store.RecordTriggerEvent(ctx, domain.TriggerEvent{
			TriggerRuleID: rule.ID,
			RepositoryID:  rule.RepositoryID,
			Source:        rule.Source,
			EventType:     parsed.EventType,
			DedupeKey:     parsed.DedupeKey,
			Status:        domain.TriggerEventError,
			Reason:        fmt.Sprintf("task %q not found", parsed.TaskID),
			PayloadJSON:   rawPayload,
		})
		return ProcessOutcome{Event: ev}, nil
	}
	if task.Status != domain.TaskAwaitingPlanApproval || task.WorkflowRunID == "" {
		ev, _ := p.Store.RecordTriggerEvent(ctx, domain.TriggerEvent{
			TriggerRuleID: rule.ID,
			RepositoryID:  rule.RepositoryID,
			Source:        rule.Source,
			EventType:     parsed.EventType,
			DedupeKey:     parsed.DedupeKey,
			Status:        domain.TriggerEventIgnored,
			TaskID:        task.ID,
			Reason:        fmt.Sprintf("task %s is in status %s (not awaiting approval)", task.ID, task.Status),
			PayloadJSON:   rawPayload,
		})
		return ProcessOutcome{Event: ev}, nil
	}

	approved := parsed.Action == ActionApprovePlan
	sigPayload, _ := json.Marshal(domain.PlanDecision{
		Approved: approved,
		Reviewer: parsed.Reviewer,
		Comment:  parsed.Comment,
	})
	if err := p.Store.SendWorkflowSignal(ctx, task.WorkflowRunID, workflow.SignalPlanDecision, sigPayload); err != nil {
		return ProcessOutcome{}, err
	}

	ev, _ := p.Store.RecordTriggerEvent(ctx, domain.TriggerEvent{
		TriggerRuleID: rule.ID,
		RepositoryID:  rule.RepositoryID,
		Source:        rule.Source,
		EventType:     parsed.EventType,
		DedupeKey:     parsed.DedupeKey,
		Status:        domain.TriggerEventAccepted,
		TaskID:        task.ID,
		Reason:        fmt.Sprintf("delivered %s signal from @%s", parsed.EventType, parsed.Reviewer),
		PayloadJSON:   rawPayload,
	})
	return ProcessOutcome{Event: ev, Task: &task, WorkflowRunID: task.WorkflowRunID}, nil
}

func (p *Processor) notify(ctx context.Context, ev notify.Event) {
	if p.Notifier == nil {
		return
	}
	if err := p.Notifier.Notify(ctx, ev); err != nil && p.Logger != nil {
		p.Logger.Warn("notification delivery failed", "kind", ev.Kind, "err", err)
	}
}
