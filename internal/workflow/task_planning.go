package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/notify"
	"github.com/rahul-rawat/engineering-factory/internal/planning"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
	"github.com/rahul-rawat/engineering-factory/internal/review"
	"github.com/rahul-rawat/engineering-factory/internal/store"
	"github.com/rahul-rawat/engineering-factory/internal/verify"
)

const (
	KindTaskPipeline   = "task_pipeline"
	SignalPlanDecision = "plan_decision"
)

type TaskPipelineInput struct {
	TaskID      string `json:"task_id"`
	IssueNumber int    `json:"issue_number,omitempty"`
}

type TaskPipelineResult struct {
	TaskID             string                        `json:"task_id"`
	RepositoryID       string                        `json:"repository_id"`
	Status             domain.TaskStatus             `json:"status"`
	BranchName         string                        `json:"branch_name,omitempty"`
	PlanID             string                        `json:"plan_id"`
	PlanStatus         domain.PlanStatus             `json:"plan_status"`
	Plan               *contracts.ImplementationPlan `json:"plan,omitempty"`
	Decision           *domain.PlanDecision          `json:"decision,omitempty"`
	VerificationReport *contracts.VerificationReport `json:"verification_report,omitempty"`
	ReviewReport       *contracts.ReviewReport       `json:"review_report,omitempty"`
	PullRequest        *domain.PullRequestRecord     `json:"pull_request,omitempty"`
}

// TaskPipelineHandler orchestrates Stages 2 through 5 durably on internal/engine.
type TaskPipelineHandler struct {
	Store     store.Store
	GitHub    contracts.GitHubClient
	RepoMgr   *repo.Manager
	Artifacts contracts.ArtifactStore
	Planner   planning.Planner
	Agent     contracts.Agent
	Verifier  *verify.Runner
	Reviewer  review.Reviewer
	Notifier  notify.Notifier
	SkipPush  bool // skips git push (used by tests with fake GitHub clients)
	DryRunPR  bool // skips both git push and live GitHub PR creation for local dry runs
}

func (h *TaskPipelineHandler) Register(eng *engine.Engine) {
	eng.Register(KindTaskPipeline, h.Run)
}

type preparedTaskContext struct {
	Task       domain.Task       `json:"task"`
	Repository domain.Repository `json:"repository"`
	Title      string            `json:"title"`
	Description string           `json:"description"`
}

type gatheredContextOutput struct {
	HeadSHA       string                `json:"head_sha"`
	WorkspaceID   string                `json:"workspace_id,omitempty"`
	WorkspacePath string                `json:"workspace_path,omitempty"`
	Profile       contracts.RepoProfile `json:"profile"`
	Context       repo.RepoContext      `json:"context"`
}

type generatedPlanOutput struct {
	PlanID  string                       `json:"plan_id"`
	Version int                          `json:"version"`
	Plan    contracts.ImplementationPlan `json:"plan"`
}

func (h *TaskPipelineHandler) Run(ctx context.Context, rc *engine.RunContext) (any, error) {
	var input TaskPipelineInput
	if err := rc.DecodeInput(&input); err != nil {
		return nil, engine.Permanent(err)
	}
	if input.TaskID == "" {
		return nil, engine.Permanent(fmt.Errorf("task_id is required"))
	}

	h.emitLog(ctx, input.TaskID, rc.Run.ID, "workflow", "info", "Starting task pipeline for %s", input.TaskID)

	prepared, err := engine.Step(ctx, rc, "load_task_and_issue", func(ctx context.Context) (preparedTaskContext, error) {
		return h.prepareTaskAndIssue(ctx, input)
	})
	if err != nil {
		h.emitLog(ctx, input.TaskID, rc.Run.ID, "workflow", "error", "Failed loading task context: %v", err)
		h.markTaskFailed(input.TaskID)
		return nil, err
	}
	h.emitLog(ctx, prepared.Task.ID, rc.Run.ID, "workflow", "info", "Loaded task %q on %s", prepared.Title, prepared.Repository.FullName)

	gathered, err := engine.Step(ctx, rc, "gather_repo_context", func(ctx context.Context) (gatheredContextOutput, error) {
		return h.gatherRepoContext(ctx, rc.Run.ID, prepared)
	})
	if err != nil {
		h.emitLog(ctx, prepared.Task.ID, rc.Run.ID, "workflow", "error", "Failed gathering repo context: %v", err)
		h.markTaskFailed(input.TaskID)
		return nil, err
	}
	h.emitLog(ctx, prepared.Task.ID, rc.Run.ID, "workflow", "info", "Gathered context at %s (%d relevant files)", gathered.HeadSHA[:min(8, len(gathered.HeadSHA))], len(gathered.Context.RelevantFiles))

	// Always clean up the temporary analysis workspace once planning finishes (before human approval pause).
	cleanupAnalysisWorkspace := func() {
		if gathered.WorkspacePath == "" {
			return
		}
		if cleanupErr := h.RepoMgr.CleanupWorkspace(gathered.WorkspacePath); cleanupErr == nil && gathered.WorkspaceID != "" {
			cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = h.Store.UpdateWorkspaceStatus(cleanupCtx, gathered.WorkspaceID, domain.WorkspaceCleaned)
		}
	}

	const maxPlanRevisions = 5
	var generated generatedPlanOutput
	var decision domain.PlanDecision
	var prevPlan *contracts.ImplementationPlan
	var revisionFeedback string

	for revision := 1; revision <= maxPlanRevisions; revision++ {
		stepName := "generate_implementation_plan"
		signalName := SignalPlanDecision
		if revision > 1 {
			stepName = fmt.Sprintf("generate_implementation_plan_v%d", revision)
			signalName = fmt.Sprintf("%s_v%d", SignalPlanDecision, revision)
		}

		curPrev := prevPlan
		curFeedback := revisionFeedback
		generated, err = engine.Step(ctx, rc, stepName, func(ctx context.Context) (generatedPlanOutput, error) {
			if revision == 1 {
				defer cleanupAnalysisWorkspace()
			}
			return h.generateAndPersistPlan(ctx, rc.Run.ID, prepared, gathered, curPrev, curFeedback)
		})
		if err != nil {
			cleanupAnalysisWorkspace()
			h.emitLog(ctx, prepared.Task.ID, rc.Run.ID, "workflow", "error", "Plan generation failed: %v", err)
			h.markTaskFailed(input.TaskID)
			return nil, err
		}
		h.emitLog(ctx, prepared.Task.ID, rc.Run.ID, "workflow", "info", "Generated plan v%d (%d steps): %s", generated.Version, len(generated.Plan.Steps), generated.Plan.Summary)

		if prepared.Task.AutonomyMode == domain.AutonomyAutoDraftPR {
			decision = domain.PlanDecision{
				Approved: true,
				Action:   "approve",
				Reviewer: "autonomous-policy",
				Comment:  "auto-approved via autonomy_mode=auto_draft_pr",
			}
			break
		}

		// Pause durably (zero worker resources) until a human approves, rejects, or requests a revision.
		decision, err = engine.AwaitSignal[domain.PlanDecision](ctx, rc, signalName)
		if err != nil {
			return nil, err
		}

		if decision.EffectiveAction() == "revise" && revision < maxPlanRevisions {
			h.emitLog(ctx, prepared.Task.ID, rc.Run.ID, "workflow", "info", "Plan v%d revision requested by %s: %s", generated.Version, decision.Reviewer, decision.Comment)
			_, _ = h.Store.UpdateImplementationPlanDecision(ctx, generated.PlanID, domain.PlanRejected, decision.Reviewer, "Revision requested: "+decision.Comment)
			_, _ = h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskAnalyzing)
			planCopy := generated.Plan
			prevPlan = &planCopy
			revisionFeedback = decision.Comment
			continue
		}
		break
	}

	finalState, err := engine.Step(ctx, rc, "record_plan_decision", func(ctx context.Context) (TaskPipelineResult, error) {
		return h.recordPlanDecision(ctx, prepared, generated, decision)
	})
	if err != nil {
		h.markTaskFailed(input.TaskID)
		return nil, err
	}

	// Stop here if rejected or if no execution agent is configured (Stage 2-only mode).
	if decision.EffectiveAction() != "approve" || h.Agent == nil {
		return finalState, nil
	}

	return h.executePostApprovalStages(ctx, rc, prepared, gathered, generated, finalState)
}

func (h *TaskPipelineHandler) prepareTaskAndIssue(
	ctx context.Context,
	input TaskPipelineInput,
) (preparedTaskContext, error) {
	task, err := h.Store.GetTask(ctx, input.TaskID)
	if err != nil {
		return preparedTaskContext{}, engine.Permanent(fmt.Errorf("loading task %s: %w", input.TaskID, err))
	}

	repository, err := h.Store.GetRepository(ctx, task.RepositoryID)
	if err != nil {
		return preparedTaskContext{}, engine.Permanent(fmt.Errorf("loading repository %s: %w", task.RepositoryID, err))
	}

	title := task.Title
	description := task.Description

	if input.IssueNumber > 0 {
		ghIssue, err := h.GitHub.GetIssue(ctx, repository.Owner, repository.Name, input.IssueNumber)
		if err != nil {
			return preparedTaskContext{}, fmt.Errorf("fetching GitHub issue #%d: %w", input.IssueNumber, err)
		}
		num := ghIssue.Number
		_, err = h.Store.UpsertIssue(ctx, domain.Issue{
			RepositoryID:   repository.ID,
			ExternalNumber: &num,
			Title:          ghIssue.Title,
			Body:           ghIssue.Body,
			URL:            ghIssue.URL,
			State:          ghIssue.State,
			Source:         "github",
		})
		if err != nil {
			return preparedTaskContext{}, fmt.Errorf("persisting GitHub issue #%d: %w", input.IssueNumber, err)
		}
		if title == "" {
			title = ghIssue.Title
		}
		if description == "" {
			description = ghIssue.Body
		}
	}

	updatedTask, err := h.Store.UpdateTaskStatus(ctx, task.ID, domain.TaskAnalyzing)
	if err != nil {
		return preparedTaskContext{}, fmt.Errorf("transitioning task to analyzing: %w", err)
	}

	return preparedTaskContext{
		Task:        updatedTask,
		Repository:  repository,
		Title:       title,
		Description: description,
	}, nil
}

func (h *TaskPipelineHandler) gatherRepoContext(
	ctx context.Context,
	workflowRunID string,
	prepared preparedTaskContext,
) (gatheredContextOutput, error) {
	token, err := h.GitHub.GetCloneToken(ctx, prepared.Repository.Owner, prepared.Repository.Name)
	if err != nil {
		return gatheredContextOutput{}, fmt.Errorf("resolving clone token: %w", err)
	}

	mirrorPath, err := h.RepoMgr.SyncMirror(ctx, prepared.Repository.ID, prepared.Repository.CloneURL, token)
	if err != nil {
		return gatheredContextOutput{}, err
	}

	wsID := domain.NewID("ws")
	checkedOut, err := h.RepoMgr.CheckoutWorkspace(ctx, repo.CheckoutOptions{
		MirrorPath:    mirrorPath,
		WorkspaceID:   wsID,
		DefaultBranch: prepared.Repository.DefaultBranch,
	})
	if err != nil {
		return gatheredContextOutput{}, err
	}

	_, _ = h.Store.CreateWorkspace(ctx, domain.Workspace{
		ID:            wsID,
		RepositoryID:  prepared.Repository.ID,
		WorkflowRunID: workflowRunID,
		Path:          checkedOut.WorkspacePath,
		BranchName:    prepared.Repository.DefaultBranch,
		BaseSHA:       checkedOut.HeadSHA,
		Status:        domain.WorkspaceReady,
	})

	// Keep this temporary analysis workspace alive through generate_implementation_plan
	// so harness-first planners (Claude Code / Codex / Gemini / Antigravity) can explore
	// the checked-out codebase in read-only mode before we clean it up prior to plan approval.

	var profile contracts.RepoProfile
	if prepared.Repository.Profile != nil {
		profile = *prepared.Repository.Profile
	} else {
		profile, err = repo.DetectProfile(ctx, checkedOut.WorkspacePath, repo.DetectOptions{
			DefaultBranch:  prepared.Repository.DefaultBranch,
			HeadSHA:        checkedOut.HeadSHA,
			OverrideConfig: prepared.Repository.OverrideConfig,
		})
		if err != nil {
			_ = h.RepoMgr.CleanupWorkspace(checkedOut.WorkspacePath)
			return gatheredContextOutput{}, err
		}
	}

	repoCtx, err := repo.GatherContext(ctx, checkedOut.WorkspacePath, repo.ContextOptions{
		Title:       prepared.Title,
		Description: prepared.Description,
	})
	if err != nil {
		_ = h.RepoMgr.CleanupWorkspace(checkedOut.WorkspacePath)
		return gatheredContextOutput{}, fmt.Errorf("gathering repository context: %w", err)
	}

	ctxJSON, _ := json.Marshal(repoCtx)
	_, _ = h.Store.CreateArtifact(ctx, domain.Artifact{
		RepositoryID:  prepared.Repository.ID,
		WorkflowRunID: workflowRunID,
		Kind:          "repo_context",
		ContentType:   "application/json",
		ContentJSON:   ctxJSON,
	})

	return gatheredContextOutput{
		HeadSHA:       checkedOut.HeadSHA,
		WorkspaceID:   wsID,
		WorkspacePath: checkedOut.WorkspacePath,
		Profile:       profile,
		Context:       repoCtx,
	}, nil
}

func (h *TaskPipelineHandler) generateAndPersistPlan(
	ctx context.Context,
	workflowRunID string,
	prepared preparedTaskContext,
	gathered gatheredContextOutput,
	previousPlan *contracts.ImplementationPlan,
	revisionFeedback string,
) (generatedPlanOutput, error) {
	wsPath := gathered.WorkspacePath
	if wsPath != "" {
		if _, statErr := os.Stat(wsPath); statErr != nil {
			wsPath = ""
		}
	}
	// If revising an earlier plan after the initial analysis clone was cleaned up, check out a fresh read-only clone.
	var cleanupRevisionWS func()
	if wsPath == "" && previousPlan != nil && prepared.Repository.MirrorPath != "" {
		wsID := domain.NewID("ws")
		if checked, err := h.RepoMgr.CheckoutWorkspace(ctx, repo.CheckoutOptions{
			MirrorPath:    prepared.Repository.MirrorPath,
			WorkspaceID:   wsID,
			DefaultBranch: prepared.Repository.DefaultBranch,
		}); err == nil {
			wsPath = checked.WorkspacePath
			cleanupRevisionWS = func() { _ = h.RepoMgr.CleanupWorkspace(checked.WorkspacePath) }
		}
	}
	if cleanupRevisionWS != nil {
		defer cleanupRevisionWS()
	}

	providerOverride := strings.TrimSpace(prepared.Task.AgentProvider)
	if providerOverride == "" {
		providerOverride = strings.TrimSpace(prepared.Repository.DefaultAgentProvider)
	}
	plannerModel := strings.TrimSpace(prepared.Task.PlannerModel)
	if plannerModel == "" {
		plannerModel = strings.TrimSpace(prepared.Repository.DefaultPlannerModel)
	}

	var repoInstructions string
	if wsPath != "" {
		if hc, hcErr := repo.LoadHarnessContext(wsPath, prepared.Repository.OverrideConfig); hcErr == nil {
			repoInstructions = hc.Instructions
			if cleanupMCP, mcpErr := repo.MaterializeMCPConfig(wsPath, hc.MCPServers); mcpErr == nil {
				defer cleanupMCP()
			}
		}
	}

	h.emitLog(ctx, prepared.Task.ID, workflowRunID, "workflow", "info", "Running planner=%s provider=%s model=%s", h.Planner.Name(), firstOrAuto(providerOverride), firstOrAuto(plannerModel))

	resp, err := h.Planner.GeneratePlan(ctx, planning.PlanRequest{
		TaskID:           prepared.Task.ID,
		WorkflowRunID:    workflowRunID,
		RepoFullName:     prepared.Repository.FullName,
		Title:            prepared.Title,
		Description:      prepared.Description,
		WorkspacePath:    wsPath,
		ProviderOverride: providerOverride,
		ModelOverride:    plannerModel,
		PreviousPlan:     previousPlan,
		RevisionFeedback: revisionFeedback,
		RepoInstructions: repoInstructions,
		Profile:          gathered.Profile,
		Context:          gathered.Context,
		LogSink: func(stream, level, line string) {
			h.emitLog(ctx, prepared.Task.ID, workflowRunID, stream, level, "%s", line)
		},
	})
	if err != nil {
		return generatedPlanOutput{}, fmt.Errorf("generating implementation plan: %w", err)
	}

	ctxSummary, _ := json.Marshal(map[string]any{
		"head_sha":       gathered.HeadSHA,
		"keywords":       gathered.Context.Keywords,
		"path_hints":     gathered.Context.PathHints,
		"relevant_count": len(gathered.Context.RelevantFiles),
	})

	planRec, err := h.Store.CreateImplementationPlan(ctx, domain.ImplementationPlanRecord{
		TaskID:             prepared.Task.ID,
		WorkflowRunID:      workflowRunID,
		Status:             domain.PlanPendingApproval,
		Plan:               resp.Plan,
		ContextSummaryJSON: ctxSummary,
		Provider:           resp.Provider,
		Model:              resp.Model,
		InputTokens:        resp.InputTokens,
		OutputTokens:       resp.OutputTokens,
	})
	if err != nil {
		return generatedPlanOutput{}, fmt.Errorf("persisting implementation plan: %w", err)
	}

	planJSON, _ := json.Marshal(resp.Plan)
	_, _ = h.Store.CreateArtifact(ctx, domain.Artifact{
		RepositoryID:  prepared.Repository.ID,
		WorkflowRunID: workflowRunID,
		Kind:          "implementation_plan",
		SchemaVersion: contracts.SchemaImplementationPlanV1,
		ContentType:   "application/json",
		ContentJSON:   planJSON,
	})

	if _, err := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskAwaitingPlanApproval); err != nil {
		return generatedPlanOutput{}, fmt.Errorf("transitioning task to awaiting_plan_approval: %w", err)
	}

	if prepared.Task.AutonomyMode != domain.AutonomyAutoDraftPR {
		h.sendNotification(ctx, notify.Event{
			Kind:       notify.EventPlanAwaitingApproval,
			Title:      fmt.Sprintf("Plan ready for approval: %s", prepared.Title),
			Message:    fmt.Sprintf("Task %s on %s is awaiting human plan approval.", prepared.Task.ID, prepared.Repository.FullName),
			Repository: prepared.Repository.FullName,
			TaskID:     prepared.Task.ID,
		})
	}

	return generatedPlanOutput{
		PlanID:  planRec.ID,
		Version: planRec.Version,
		Plan:    resp.Plan,
	}, nil
}

func (h *TaskPipelineHandler) sendNotification(ctx context.Context, ev notify.Event) {
	if h.Notifier == nil {
		return
	}
	_ = h.Notifier.Notify(ctx, ev)
}

func (h *TaskPipelineHandler) emitLog(
	ctx context.Context,
	taskID string,
	workflowRunID string,
	stream string,
	level string,
	format string,
	args ...any,
) {
	if h.Store == nil || taskID == "" {
		return
	}
	msg := fmt.Sprintf(format, args...)
	logCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	_, _ = h.Store.AppendTaskLog(logCtx, domain.TaskLogEvent{
		TaskID:        taskID,
		WorkflowRunID: workflowRunID,
		Stream:        stream,
		Level:         level,
		Message:       msg,
	})
}

func (h *TaskPipelineHandler) recordPlanDecision(
	ctx context.Context,
	prepared preparedTaskContext,
	generated generatedPlanOutput,
	decision domain.PlanDecision,
) (TaskPipelineResult, error) {
	planStatus := domain.PlanRejected
	nextTaskStatus := domain.TaskRejected
	if decision.EffectiveAction() == "approve" {
		planStatus = domain.PlanApproved
		nextTaskStatus = domain.TaskImplementing
	}

	if _, err := h.Store.UpdateImplementationPlanDecision(
		ctx,
		generated.PlanID,
		planStatus,
		decision.Reviewer,
		decision.Comment,
	); err != nil {
		return TaskPipelineResult{}, fmt.Errorf("recording plan decision: %w", err)
	}

	updatedTask, err := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, nextTaskStatus)
	if err != nil {
		return TaskPipelineResult{}, fmt.Errorf("transitioning task after plan decision: %w", err)
	}

	return TaskPipelineResult{
		TaskID:       updatedTask.ID,
		RepositoryID: updatedTask.RepositoryID,
		Status:       updatedTask.Status,
		PlanID:       generated.PlanID,
		PlanStatus:   planStatus,
		Plan:         &generated.Plan,
		Decision:     &decision,
	}, nil
}

func (h *TaskPipelineHandler) markTaskFailed(taskID string) {
	if taskID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = h.Store.UpdateTaskStatus(ctx, taskID, domain.TaskFailed)
}
