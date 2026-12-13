package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/internal/engine"
	"github.com/rahul-rawat/engineering-factory/internal/notify"
	"github.com/rahul-rawat/engineering-factory/internal/repo"
	"github.com/rahul-rawat/engineering-factory/internal/review"
	"github.com/rahul-rawat/engineering-factory/internal/sandbox"
	"github.com/rahul-rawat/engineering-factory/internal/verify"
)

type taskWorkspaceOutput struct {
	WorkspaceID   string `json:"workspace_id"`
	WorkspacePath string `json:"workspace_path"`
	BranchName    string `json:"branch_name"`
	BaseSHA       string `json:"base_sha"`
}

type agentExecStepOutput struct {
	Result  contracts.AgentResult `json:"result"`
	HeadSHA string                `json:"head_sha"`
}

// executePostApprovalStages runs Stage 3 (Agent Execution), Stage 4 (Verification & Bounded Repair),
// and Stage 5 (Independent Review & Draft PR Delivery) durably after plan approval.
func (h *TaskPipelineHandler) executePostApprovalStages(
	ctx context.Context,
	rc *engine.RunContext,
	prepared preparedTaskContext,
	gathered gatheredContextOutput,
	generated generatedPlanOutput,
	result TaskPipelineResult,
) (TaskPipelineResult, error) {
	ws, err := engine.Step(ctx, rc, "checkout_task_workspace", func(ctx context.Context) (taskWorkspaceOutput, error) {
		return h.checkoutTaskWorkspace(ctx, rc.Run.ID, prepared)
	})
	if err != nil {
		h.markTaskFailed(prepared.Task.ID)
		return TaskPipelineResult{}, err
	}
	result.BranchName = ws.BranchName

	preserveWorkspace := true
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if preserveWorkspace {
			_ = h.Store.UpdateWorkspaceStatus(cleanupCtx, ws.WorkspaceID, domain.WorkspaceFailed)
			return
		}
		if cleanupErr := h.RepoMgr.CleanupWorkspace(ws.WorkspacePath); cleanupErr == nil {
			_ = h.Store.UpdateWorkspaceStatus(cleanupCtx, ws.WorkspaceID, domain.WorkspaceCleaned)
		}
	}()

	// Stage 3: Initial implementation run.
	implOut, err := engine.Step(ctx, rc, "agent_implement", func(ctx context.Context) (agentExecStepOutput, error) {
		return h.runAgentAttempt(ctx, rc.Run.ID, prepared, generated, ws, "implement", 1, "", nil)
	})
	if err != nil {
		h.markTaskFailed(prepared.Task.ID)
		return TaskPipelineResult{}, err
	}
	if implOut.Result.Status != "completed" {
		h.markTaskFailed(prepared.Task.ID)
		return TaskPipelineResult{}, fmt.Errorf("implementation agent finished with status %q: %s", implOut.Result.Status, implOut.Result.Error)
	}

	if _, err := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskVerifying); err != nil {
		h.markTaskFailed(prepared.Task.ID)
		return TaskPipelineResult{}, err
	}

	// Stage 4: Verification + Bounded Repair Loop (resuming the harness session when supported).
	maxRepairs := prepared.Task.MaxRepairAttempts
	if maxRepairs < 0 {
		maxRepairs = 0
	}

	currentHeadSHA := implOut.HeadSHA
	activeSessionID := implOut.Result.SessionID
	var latestReport contracts.VerificationReport

	for attempt := 0; attempt <= maxRepairs; attempt++ {
		verifyStepName := fmt.Sprintf("verify_attempt_%d", attempt+1)
		skipBootstrap := attempt > 0
		report, err := engine.Step(ctx, rc, verifyStepName, func(ctx context.Context) (contracts.VerificationReport, error) {
			return h.runTaskVerification(
				ctx,
				rc.Run.ID,
				prepared,
				ws,
				gathered.Profile,
				currentHeadSHA,
				attempt+1,
				skipBootstrap,
			)
		})
		if err != nil {
			h.markTaskFailed(prepared.Task.ID)
			return TaskPipelineResult{}, err
		}
		latestReport = report
		result.VerificationReport = &latestReport

		if report.Status == contracts.VerificationStatusPassed {
			break
		}

		if attempt == maxRepairs {
			// Bounded repair attempts exhausted: stop safely and escalate for human intervention.
			updated, _ := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskNeedsHuman)
			result.Status = updated.Status
			preserveWorkspace = true
			h.sendNotification(ctx, notify.Event{
				Kind:       notify.EventNeedsHuman,
				Title:      fmt.Sprintf("Task needs human intervention: %s", prepared.Title),
				Message:    fmt.Sprintf("Verification still failed after %d repair attempt(s) on %s.", maxRepairs, prepared.Repository.FullName),
				Repository: prepared.Repository.FullName,
				TaskID:     prepared.Task.ID,
			})
			return result, nil
		}

		// Transition to repairing and feed actionable diagnostics back to the coding agent.
		if _, err := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskRepairing); err != nil {
			h.markTaskFailed(prepared.Task.ID)
			return TaskPipelineResult{}, err
		}
		_, _ = h.Store.IncrementTaskRepairAttempts(ctx, prepared.Task.ID)

		repairCtx := &contracts.RepairContext{
			PreviousReport: report,
			FailureSummary: h.collectFailureDiagnostics(ctx, report),
		}
		repairStepName := fmt.Sprintf("agent_repair_%d", attempt+1)
		resumeID := activeSessionID
		repairOut, err := engine.Step(ctx, rc, repairStepName, func(ctx context.Context) (agentExecStepOutput, error) {
			return h.runAgentAttempt(ctx, rc.Run.ID, prepared, generated, ws, "repair", attempt+1, resumeID, repairCtx)
		})
		if err != nil {
			h.markTaskFailed(prepared.Task.ID)
			return TaskPipelineResult{}, err
		}
		currentHeadSHA = repairOut.HeadSHA
		if repairOut.Result.SessionID != "" {
			activeSessionID = repairOut.Result.SessionID
		}

		if _, err := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskVerifying); err != nil {
			h.markTaskFailed(prepared.Task.ID)
			return TaskPipelineResult{}, err
		}
	}

	// Stage 5: Independent Read-Only Review.
	if _, err := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskReviewing); err != nil {
		h.markTaskFailed(prepared.Task.ID)
		return TaskPipelineResult{}, err
	}

	reviewer := h.Reviewer
	if reviewer == nil {
		reviewer = review.NewHeuristicReviewer()
	}

	revRecord, err := engine.Step(ctx, rc, "independent_review", func(ctx context.Context) (domain.ReviewRecord, error) {
		return h.runIndependentReview(ctx, rc.Run.ID, prepared, generated, ws, latestReport, reviewer)
	})
	if err != nil {
		h.markTaskFailed(prepared.Task.ID)
		return TaskPipelineResult{}, err
	}
	result.ReviewReport = &revRecord.Report

	if revRecord.Verdict == "block" {
		updated, _ := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskNeedsHuman)
		result.Status = updated.Status
		preserveWorkspace = true
		h.sendNotification(ctx, notify.Event{
			Kind:       notify.EventNeedsHuman,
			Title:      fmt.Sprintf("Independent review blocked PR: %s", prepared.Title),
			Message:    revRecord.Report.Summary,
			Repository: prepared.Repository.FullName,
			TaskID:     prepared.Task.ID,
		})
		return result, nil
	}

	// Stage 5: Host-side branch push & Draft GitHub Pull Request creation.
	if _, err := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskCreatingPR); err != nil {
		h.markTaskFailed(prepared.Task.ID)
		return TaskPipelineResult{}, err
	}

	prRecord, err := engine.Step(ctx, rc, "create_draft_pr", func(ctx context.Context) (domain.PullRequestRecord, error) {
		return h.pushAndCreateDraftPR(ctx, rc.Run.ID, prepared, generated, ws, currentHeadSHA, latestReport, revRecord.Report)
	})
	if err != nil {
		h.markTaskFailed(prepared.Task.ID)
		return TaskPipelineResult{}, err
	}
	result.PullRequest = &prRecord

	updated, err := h.Store.UpdateTaskStatus(ctx, prepared.Task.ID, domain.TaskPRCreated)
	if err != nil {
		return TaskPipelineResult{}, err
	}
	result.Status = updated.Status
	preserveWorkspace = false
	h.sendNotification(ctx, notify.Event{
		Kind:       notify.EventPRCreated,
		Title:      fmt.Sprintf("Draft PR ready: %s", prepared.Title),
		Message:    fmt.Sprintf("Opened Draft PR #%d on %s (%s).", prRecord.PRNumber, prepared.Repository.FullName, prRecord.HeadBranch),
		Repository: prepared.Repository.FullName,
		TaskID:     prepared.Task.ID,
		URL:        prRecord.URL,
	})
	return result, nil
}

func (h *TaskPipelineHandler) checkoutTaskWorkspace(
	ctx context.Context,
	workflowRunID string,
	prepared preparedTaskContext,
) (taskWorkspaceOutput, error) {
	token, err := h.GitHub.GetCloneToken(ctx, prepared.Repository.Owner, prepared.Repository.Name)
	if err != nil {
		return taskWorkspaceOutput{}, fmt.Errorf("resolving clone token: %w", err)
	}

	mirrorPath, err := h.RepoMgr.SyncMirror(ctx, prepared.Repository.ID, prepared.Repository.CloneURL, token)
	if err != nil {
		return taskWorkspaceOutput{}, err
	}

	branchName := strings.TrimSpace(prepared.Task.BranchName)
	existingBranch := prepared.Task.PRNumber > 0 && branchName != ""
	if branchName == "" {
		branchName = repo.SlugifyBranchName(prepared.Task.ID, prepared.Title)
	}
	wsID := domain.NewID("ws")
	checkedOut, err := h.RepoMgr.CheckoutWorkspace(ctx, repo.CheckoutOptions{
		MirrorPath:     mirrorPath,
		WorkspaceID:    wsID,
		DefaultBranch:  prepared.Repository.DefaultBranch,
		BranchName:     branchName,
		ExistingBranch: existingBranch,
	})
	if err != nil {
		return taskWorkspaceOutput{}, err
	}
	if existingBranch {
		h.emitLog(ctx, prepared.Task.ID, workflowRunID, "workflow", "info", "Checked out existing PR #%d branch %q at %s", prepared.Task.PRNumber, branchName, checkedOut.HeadSHA[:min(8, len(checkedOut.HeadSHA))])
	} else {
		h.emitLog(ctx, prepared.Task.ID, workflowRunID, "workflow", "info", "Checked out new task branch %q from %s", branchName, checkedOut.HeadSHA[:min(8, len(checkedOut.HeadSHA))])
	}

	_, err = h.Store.CreateWorkspace(ctx, domain.Workspace{
		ID:            wsID,
		RepositoryID:  prepared.Repository.ID,
		WorkflowRunID: workflowRunID,
		Path:          checkedOut.WorkspacePath,
		BranchName:    branchName,
		BaseSHA:       checkedOut.HeadSHA,
		Status:        domain.WorkspaceInUse,
	})
	if err != nil {
		return taskWorkspaceOutput{}, fmt.Errorf("recording task workspace: %w", err)
	}
	_ = h.Store.UpdateTaskBranch(ctx, prepared.Task.ID, branchName)

	return taskWorkspaceOutput{
		WorkspaceID:   wsID,
		WorkspacePath: checkedOut.WorkspacePath,
		BranchName:    branchName,
		BaseSHA:       checkedOut.HeadSHA,
	}, nil
}

func (h *TaskPipelineHandler) runAgentAttempt(
	ctx context.Context,
	workflowRunID string,
	prepared preparedTaskContext,
	generated generatedPlanOutput,
	ws taskWorkspaceOutput,
	mode string,
	attempt int,
	resumeSessionID string,
	repairCtx *contracts.RepairContext,
) (agentExecStepOutput, error) {
	providerOverride := strings.TrimSpace(prepared.Task.AgentProvider)
	if providerOverride == "" {
		providerOverride = strings.TrimSpace(prepared.Repository.DefaultAgentProvider)
	}
	modelOverride := strings.TrimSpace(prepared.Task.AgentModel)
	if modelOverride == "" {
		modelOverride = strings.TrimSpace(prepared.Repository.DefaultAgentModel)
	}

	if resumeSessionID != "" {
		h.emitLog(ctx, prepared.Task.ID, workflowRunID, "agent", "info", "Starting agent phase=%s attempt=%d provider=%s model=%s (resuming session %s)", mode, attempt, firstOrAuto(providerOverride), firstOrAuto(modelOverride), resumeSessionID[:min(12, len(resumeSessionID))])
	} else {
		h.emitLog(ctx, prepared.Task.ID, workflowRunID, "agent", "info", "Starting agent phase=%s attempt=%d provider=%s model=%s", mode, attempt, firstOrAuto(providerOverride), firstOrAuto(modelOverride))
	}

	var repoInstructions string
	cleanupMCP := func() {}
	if hc, hcErr := repo.LoadHarnessContext(ws.WorkspacePath, prepared.Repository.OverrideConfig); hcErr == nil {
		repoInstructions = hc.Instructions
		if len(hc.SkillFiles) > 0 || len(hc.MCPServers) > 0 {
			h.emitLog(ctx, prepared.Task.ID, workflowRunID, "agent", "info", "Loaded repo context: %d skill(s), %d MCP server(s)", len(hc.SkillFiles), len(hc.MCPServers))
		}
		if fn, mcpErr := repo.MaterializeMCPConfig(ws.WorkspacePath, hc.MCPServers); mcpErr == nil {
			cleanupMCP = fn
		}
	}

	assignment := contracts.TaskAssignment{
		SchemaVersion:    contracts.SchemaTaskAssignmentV1,
		TaskID:           prepared.Task.ID,
		WorkflowRunID:    workflowRunID,
		Mode:             mode,
		Attempt:          attempt,
		WorkspacePath:    ws.WorkspacePath,
		BaseSHA:          ws.BaseSHA,
		BranchName:       ws.BranchName,
		ProviderOverride: providerOverride,
		ModelOverride:    modelOverride,
		RepoInstructions: repoInstructions,
		ResumeSessionID:  resumeSessionID,
		Plan:             generated.Plan,
		RepairContext:    repairCtx,
		Constraints: contracts.TaskConstraints{
			TimeoutSeconds:         900, // ADR-001 guardrail: 15m
			AllowGitPush:           false,
			AllowDependencyChanges: false,
			MaxTurns:               40,
		},
		LogSink: func(stream, level, line string) {
			h.emitLog(ctx, prepared.Task.ID, workflowRunID, stream, level, "%s", line)
		},
	}

	agentRes, execErr := h.Agent.Execute(ctx, assignment)
	cleanupMCP() // Always remove temporary generated .mcp.json before committing changes.
	h.emitLog(ctx, prepared.Task.ID, workflowRunID, "agent", "info", "Agent finished status=%s provider=%s model=%s duration=%dms", agentRes.Status, agentRes.Provider, agentRes.Model, agentRes.Usage.DurationMS)

	commitMsg := fmt.Sprintf("factory(%s): %s", mode, prepared.Title)
	headSHA, _, commitErr := h.RepoMgr.CommitAllChanges(ctx, ws.WorkspacePath, prepared.Task.ID, commitMsg)
	if commitErr == nil {
		if files, err := h.RepoMgr.ListChangedFiles(ctx, ws.WorkspacePath, ws.BaseSHA); err == nil && len(files) > 0 {
			agentRes.ChangedFiles = files
		}
		if commits, err := h.RepoMgr.ListCommitsSince(ctx, ws.WorkspacePath, ws.BaseSHA); err == nil {
			agentRes.Commits = commits
		}
	}

	_, _ = h.Store.UpsertAgentRun(ctx, domain.AgentRun{
		IdempotencyKey:   fmt.Sprintf("%s:%s:%d", workflowRunID, mode, attempt),
		TaskID:           prepared.Task.ID,
		WorkflowRunID:    workflowRunID,
		WorkspaceID:      ws.WorkspaceID,
		Phase:            mode,
		Attempt:          attempt,
		Provider:         agentRes.Provider,
		Model:            agentRes.Model,
		Status:           agentRes.Status,
		Summary:          agentRes.Summary,
		ChangedFiles:     agentRes.ChangedFiles,
		Commits:          agentRes.Commits,
		InputTokens:      agentRes.Usage.InputTokens,
		OutputTokens:     agentRes.Usage.OutputTokens,
		EstimatedCostUSD: agentRes.Usage.EstimatedCostUSD,
		DurationMS:       agentRes.Usage.DurationMS,
		RawLogURI:        agentRes.RawLogURI,
		ErrorMessage:     agentRes.Error,
	})

	if execErr != nil {
		return agentExecStepOutput{Result: agentRes, HeadSHA: headSHA}, execErr
	}
	return agentExecStepOutput{Result: agentRes, HeadSHA: headSHA}, nil
}

func (h *TaskPipelineHandler) runTaskVerification(
	ctx context.Context,
	workflowRunID string,
	prepared preparedTaskContext,
	ws taskWorkspaceOutput,
	profile contracts.RepoProfile,
	headSHA string,
	attempt int,
	skipBootstrap bool,
) (contracts.VerificationReport, error) {
	if h.Verifier == nil {
		return contracts.VerificationReport{
			SchemaVersion:    contracts.SchemaVerificationReportV1,
			Status:           contracts.VerificationStatusPassed,
			HeadSHA:          headSHA,
			Checks:           []contracts.CheckResult{},
			KnownLimitations: []string{"no verifier configured"},
		}, nil
	}

	h.emitLog(ctx, prepared.Task.ID, workflowRunID, "verify", "info", "Running offline verification attempt #%d (head=%s)", attempt, headSHA[:min(8, len(headSHA))])

	report, err := h.Verifier.Run(ctx, verify.RunRequest{
		ArtifactPrefix: fmt.Sprintf("tasks/%s/%s/verify-%d", prepared.Task.ID, workflowRunID, attempt),
		WorkspaceDir:   ws.WorkspacePath,
		HeadSHA:        headSHA,
		Profile:        profile,
		Limits:         sandbox.DefaultLimits(),
		SkipBootstrap:  skipBootstrap,
	})
	if err != nil {
		h.emitLog(ctx, prepared.Task.ID, workflowRunID, "verify", "error", "Verification runner error: %v", err)
		return contracts.VerificationReport{}, err
	}

	for _, c := range report.Checks {
		lvl := "info"
		if c.Status == contracts.CheckStatusFailed || c.Status == contracts.CheckStatusError {
			lvl = "error"
		}
		h.emitLog(ctx, prepared.Task.ID, workflowRunID, "verify", lvl, "[%s] %s (%dms): %s", c.Status, c.Kind, c.DurationMS, c.Summary)
	}

	if stats, statErr := h.RepoMgr.GetDiffStats(ctx, ws.WorkspacePath, ws.BaseSHA); statErr == nil {
		report.DiffStats = &stats
	}

	_, err = h.Store.UpsertVerificationRun(ctx, domain.VerificationRun{
		IdempotencyKey: fmt.Sprintf("%s:verify:%d", workflowRunID, attempt),
		RepositoryID:   prepared.Repository.ID,
		WorkflowRunID:  workflowRunID,
		TaskID:         prepared.Task.ID,
		Kind:           "task",
		Status:         report.Status,
		HeadSHA:        headSHA,
		Report:         report,
	})
	if err != nil {
		return contracts.VerificationReport{}, fmt.Errorf("persisting task verification run: %w", err)
	}
	return report, nil
}

func (h *TaskPipelineHandler) collectFailureDiagnostics(ctx context.Context, report contracts.VerificationReport) string {
	var b strings.Builder
	for _, check := range report.Checks {
		if check.Status != contracts.CheckStatusFailed && check.Status != contracts.CheckStatusError {
			continue
		}
		fmt.Fprintf(&b, "Check %q (%s): %s\n", check.Kind, check.Command, check.Summary)
		if h.Artifacts != nil && check.LogURI != "" {
			if raw, err := h.Artifacts.Get(ctx, check.LogURI); err == nil {
				excerpt := strings.TrimSpace(string(raw))
				if len(excerpt) > 2000 {
					excerpt = excerpt[len(excerpt)-2000:]
				}
				fmt.Fprintf(&b, "--- log excerpt ---\n%s\n", excerpt)
			}
		}
	}
	return b.String()
}

func (h *TaskPipelineHandler) runIndependentReview(
	ctx context.Context,
	workflowRunID string,
	prepared preparedTaskContext,
	generated generatedPlanOutput,
	ws taskWorkspaceOutput,
	report contracts.VerificationReport,
	reviewer review.Reviewer,
) (domain.ReviewRecord, error) {
	diff, truncated, err := h.RepoMgr.GetDiff(ctx, ws.WorkspacePath, ws.BaseSHA, 128<<10)
	if err != nil {
		return domain.ReviewRecord{}, fmt.Errorf("computing diff for independent review: %w", err)
	}
	changedFiles, err := h.RepoMgr.ListChangedFiles(ctx, ws.WorkspacePath, ws.BaseSHA)
	if err != nil {
		return domain.ReviewRecord{}, fmt.Errorf("listing changed files for review: %w", err)
	}

	// Persist unified diff artifact so the Dashboard Diff viewer renders it directly.
	var diffURI string
	if h.Artifacts != nil {
		diffKey := fmt.Sprintf("tasks/%s/%s/diff.patch", prepared.Task.ID, workflowRunID)
		if uri, putErr := h.Artifacts.Put(ctx, diffKey, []byte(diff), "text/x-diff"); putErr == nil {
			diffURI = uri
		}
	}
	diffPayload, _ := json.Marshal(domain.TaskDiff{
		TaskID:       prepared.Task.ID,
		HeadSHA:      report.HeadSHA,
		BaseSHA:      ws.BaseSHA,
		BranchName:   ws.BranchName,
		ChangedFiles: changedFiles,
		DiffStats:    report.DiffStats,
		Diff:         diff,
		Truncated:    truncated,
	})
	_, _ = h.Store.CreateArtifact(ctx, domain.Artifact{
		RepositoryID:  prepared.Repository.ID,
		WorkflowRunID: workflowRunID,
		Kind:          "task_diff",
		ContentType:   "application/json",
		StorageURI:    diffURI,
		ContentJSON:   diffPayload,
	})

	providerOverride := strings.TrimSpace(prepared.Task.AgentProvider)
	if providerOverride == "" {
		providerOverride = strings.TrimSpace(prepared.Repository.DefaultAgentProvider)
	}
	reviewerModel := strings.TrimSpace(prepared.Task.ReviewerModel)
	if reviewerModel == "" {
		reviewerModel = strings.TrimSpace(prepared.Repository.DefaultReviewerModel)
	}

	h.emitLog(ctx, prepared.Task.ID, workflowRunID, "review", "info", "Starting independent read-only review (%s, %d changed files)", reviewer.Name(), len(changedFiles))

	resp, err := reviewer.Review(ctx, review.ReviewRequest{
		TaskID:             prepared.Task.ID,
		WorkflowRunID:      workflowRunID,
		RepoFullName:       prepared.Repository.FullName,
		Title:              prepared.Title,
		Description:        prepared.Description,
		WorkspacePath:      ws.WorkspacePath,
		ProviderOverride:   providerOverride,
		ModelOverride:      reviewerModel,
		Plan:               generated.Plan,
		VerificationReport: report,
		Diff:               diff,
		DiffTruncated:      truncated,
		ChangedFiles:       changedFiles,
		LogSink: func(stream, level, line string) {
			h.emitLog(ctx, prepared.Task.ID, workflowRunID, "review", level, "%s", line)
		},
	})
	if err != nil {
		return domain.ReviewRecord{}, fmt.Errorf("independent review failed: %w", err)
	}
	h.emitLog(ctx, prepared.Task.ID, workflowRunID, "review", "info", "Review completed verdict=%s provider=%s model=%s findings=%d", resp.Report.Verdict, resp.Provider, resp.Model, len(resp.Report.Findings))

	return h.Store.UpsertReview(ctx, domain.ReviewRecord{
		IdempotencyKey: fmt.Sprintf("%s:review:1", workflowRunID),
		TaskID:         prepared.Task.ID,
		WorkflowRunID:  workflowRunID,
		Verdict:        resp.Report.Verdict,
		Provider:       resp.Provider,
		Model:          resp.Model,
		Report:         resp.Report,
	})
}

func (h *TaskPipelineHandler) pushAndCreateDraftPR(
	ctx context.Context,
	workflowRunID string,
	prepared preparedTaskContext,
	generated generatedPlanOutput,
	ws taskWorkspaceOutput,
	headSHA string,
	verifyReport contracts.VerificationReport,
	reviewReport contracts.ReviewReport,
) (domain.PullRequestRecord, error) {
	if headSHA == "" || headSHA == ws.BaseSHA {
		return domain.PullRequestRecord{}, engine.Permanent(
			fmt.Errorf("no new commits were created on branch %q relative to base %s", ws.BranchName, ws.BaseSHA),
		)
	}

	prTitle := reviewReport.RecommendedPRTitle
	if strings.TrimSpace(prTitle) == "" {
		prTitle = prepared.Title
	}
	prBody := formatDraftPRBody(prepared, generated, workflowRunID, verifyReport, reviewReport)

	if h.DryRunPR {
		if h.Artifacts != nil {
			key := fmt.Sprintf("tasks/%s/%s/draft-pr-body.md", prepared.Task.ID, workflowRunID)
			if uri, err := h.Artifacts.Put(ctx, key, []byte(prBody), "text/markdown"); err == nil {
				_, _ = h.Store.CreateArtifact(ctx, domain.Artifact{
					RepositoryID:  prepared.Repository.ID,
					WorkflowRunID: workflowRunID,
					Kind:          "draft_pr_body",
					ContentType:   "text/markdown",
					StorageURI:    uri,
				})
			}
		}
		return h.Store.UpsertPullRequest(ctx, domain.PullRequestRecord{
			IdempotencyKey: fmt.Sprintf("%s:pr:1", workflowRunID),
			RepositoryID:   prepared.Repository.ID,
			TaskID:         prepared.Task.ID,
			WorkflowRunID:  workflowRunID,
			PRNumber:       0,
			URL:            fmt.Sprintf("dry-run://%s/%s", prepared.Repository.FullName, ws.BranchName),
			HeadBranch:     ws.BranchName,
			BaseBranch:     prepared.Repository.DefaultBranch,
			HeadSHA:        headSHA,
			State:          "dry_run",
			Draft:          true,
		})
	}

	if !h.SkipPush {
		token, err := h.GitHub.GetCloneToken(ctx, prepared.Repository.Owner, prepared.Repository.Name)
		if err != nil {
			return domain.PullRequestRecord{}, fmt.Errorf("resolving push token: %w", err)
		}
		if err := h.RepoMgr.PushBranch(ctx, ws.WorkspacePath, prepared.Repository.CloneURL, ws.BranchName, token); err != nil {
			return domain.PullRequestRecord{}, err
		}
		h.emitLog(ctx, prepared.Task.ID, workflowRunID, "workflow", "info", "Pushed branch %q (%s) to GitHub", ws.BranchName, headSHA[:min(8, len(headSHA))])

		// Publish native GitHub Check Run when credentials support checks:write (GitHub App).
		conclusion := "success"
		if verifyReport.Status != contracts.VerificationStatusPassed {
			conclusion = "failure"
		}
		if _, checkErr := h.GitHub.CreateCheckRun(ctx, contracts.CheckRunRequest{
			Owner:      prepared.Repository.Owner,
			Repo:       prepared.Repository.Name,
			Name:       "Conductor Verification",
			HeadSHA:    headSHA,
			Status:     "completed",
			Conclusion: conclusion,
			Title:      fmt.Sprintf("Offline sandbox verification: %s", verifyReport.Status),
			Summary:    formatCheckRunSummary(verifyReport),
		}); checkErr != nil {
			h.emitLog(ctx, prepared.Task.ID, workflowRunID, "workflow", "warn", "Skipped native GitHub Check Run (requires GitHub App checks:write): %v", checkErr)
		} else {
			h.emitLog(ctx, prepared.Task.ID, workflowRunID, "workflow", "info", "Published native GitHub Check Run for %s", headSHA[:min(8, len(headSHA))])
		}
	}

	// Recursive PR feedback mode: update existing PR branch and post a reply comment instead of creating a duplicate PR.
	if prepared.Task.PRNumber > 0 {
		commentBody := fmt.Sprintf(
			"### Conductor Follow-Up Update (`%s`)\n\nPushed new commit `%s` addressing review feedback on `%s`.\n\n%s",
			prepared.Task.ID,
			headSHA[:min(8, len(headSHA))],
			ws.BranchName,
			formatCheckRunSummary(verifyReport),
		)
		if err := h.GitHub.CreateIssueComment(ctx, prepared.Repository.Owner, prepared.Repository.Name, prepared.Task.PRNumber, commentBody); err != nil {
			h.emitLog(ctx, prepared.Task.ID, workflowRunID, "workflow", "warn", "Could not post follow-up PR comment on #%d: %v", prepared.Task.PRNumber, err)
		}
		prURL := fmt.Sprintf("https://github.com/%s/pull/%d", prepared.Repository.FullName, prepared.Task.PRNumber)
		return h.Store.UpsertPullRequest(ctx, domain.PullRequestRecord{
			IdempotencyKey: fmt.Sprintf("%s:pr:1", workflowRunID),
			RepositoryID:   prepared.Repository.ID,
			TaskID:         prepared.Task.ID,
			WorkflowRunID:  workflowRunID,
			PRNumber:       prepared.Task.PRNumber,
			URL:            prURL,
			HeadBranch:     ws.BranchName,
			BaseBranch:     prepared.Repository.DefaultBranch,
			HeadSHA:        headSHA,
			State:          "open",
			Draft:          true,
		})
	}

	ghPR, err := h.GitHub.CreateDraftPullRequest(ctx, contracts.CreatePRRequest{
		Owner: prepared.Repository.Owner,
		Repo:  prepared.Repository.Name,
		Title: prTitle,
		Body:  prBody,
		Head:  ws.BranchName,
		Base:  prepared.Repository.DefaultBranch,
	})
	if err != nil {
		return domain.PullRequestRecord{}, fmt.Errorf("creating draft GitHub PR: %w", err)
	}

	finalSHA := ghPR.HeadSHA
	if finalSHA == "" {
		finalSHA = headSHA
	}

	return h.Store.UpsertPullRequest(ctx, domain.PullRequestRecord{
		IdempotencyKey: fmt.Sprintf("%s:pr:1", workflowRunID),
		RepositoryID:   prepared.Repository.ID,
		TaskID:         prepared.Task.ID,
		WorkflowRunID:  workflowRunID,
		PRNumber:       ghPR.Number,
		URL:            ghPR.URL,
		HeadBranch:     ws.BranchName,
		BaseBranch:     prepared.Repository.DefaultBranch,
		HeadSHA:        finalSHA,
		State:          ghPR.State,
		Draft:          ghPR.Draft,
	})
}

func formatDraftPRBody(
	prepared preparedTaskContext,
	generated generatedPlanOutput,
	workflowRunID string,
	verifyReport contracts.VerificationReport,
	reviewReport contracts.ReviewReport,
) string {
	var b strings.Builder
	b.WriteString("## Summary\n\n")
	b.WriteString(generated.Plan.Summary)
	b.WriteString("\n\n## Verification Evidence\n\n")
	fmt.Fprintf(&b, "**Overall status:** `%s`\n\n", verifyReport.Status)
	b.WriteString("| Check | Status | Command | Summary |\n|---|---|---|---|\n")
	for _, c := range verifyReport.Checks {
		cmd := c.Command
		if cmd == "" {
			cmd = "—"
		}
		fmt.Fprintf(&b, "| %s | `%s` | `%s` | %s |\n", c.Kind, c.Status, cmd, c.Summary)
	}

	b.WriteString("\n## Independent Review\n\n")
	fmt.Fprintf(&b, "**Verdict:** `%s`\n\n%s\n", reviewReport.Verdict, reviewReport.Summary)
	if len(reviewReport.Findings) > 0 {
		b.WriteString("\n### Review Findings\n")
		for _, f := range reviewReport.Findings {
			fmt.Fprintf(&b, "- **[%s]** `%s`: %s\n", f.Severity, f.File, f.Message)
		}
	}

	if len(reviewReport.Risks) > 0 || len(verifyReport.KnownLimitations) > 0 {
		b.WriteString("\n## Risks & Known Limitations\n")
		for _, r := range reviewReport.Risks {
			fmt.Fprintf(&b, "- %s\n", r)
		}
		for _, l := range verifyReport.KnownLimitations {
			fmt.Fprintf(&b, "- %s\n", l)
		}
	}

	fmt.Fprintf(&b, "\n---\n*Generated as a **Draft PR** by Conductor (`task=%s`, `workflow=%s`). Human review and merge required.*\n",
		prepared.Task.ID, workflowRunID)
	return b.String()
}

func formatCheckRunSummary(report contracts.VerificationReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "**Overall verification status:** `%s`\n\n", report.Status)
	b.WriteString("| Check | Status | Duration | Summary |\n|---|---|---|---|\n")
	for _, c := range report.Checks {
		fmt.Fprintf(&b, "| `%s` | `%s` | %dms | %s |\n", c.Kind, c.Status, c.DurationMS, c.Summary)
	}
	return b.String()
}

func firstOrAuto(v string) string {
	if strings.TrimSpace(v) == "" {
		return "auto"
	}
	return v
}
