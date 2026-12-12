package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (p *PostgresStore) UpsertIssue(ctx context.Context, issue domain.Issue) (domain.Issue, error) {
	if issue.ID == "" {
		issue.ID = domain.NewID("iss")
	}
	if issue.State == "" {
		issue.State = "open"
	}
	if issue.Source == "" {
		issue.Source = "manual"
	}

	var row pgx.Row
	if issue.ExternalNumber != nil {
		row = p.pool.QueryRow(ctx, `
			INSERT INTO issues (id, repository_id, external_number, title, body, url, state, source)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (repository_id, external_number) DO UPDATE SET
				title = EXCLUDED.title,
				body = EXCLUDED.body,
				url = EXCLUDED.url,
				state = EXCLUDED.state,
				updated_at = NOW()
			RETURNING id, repository_id, external_number, title, body, url, state, source, created_at, updated_at
		`,
			issue.ID,
			issue.RepositoryID,
			issue.ExternalNumber,
			issue.Title,
			issue.Body,
			issue.URL,
			issue.State,
			issue.Source,
		)
	} else {
		row = p.pool.QueryRow(ctx, `
			INSERT INTO issues (id, repository_id, external_number, title, body, url, state, source)
			VALUES ($1, $2, NULL, $3, $4, $5, $6, $7)
			RETURNING id, repository_id, external_number, title, body, url, state, source, created_at, updated_at
		`,
			issue.ID,
			issue.RepositoryID,
			issue.Title,
			issue.Body,
			issue.URL,
			issue.State,
			issue.Source,
		)
	}

	return scanIssue(row)
}

func (p *PostgresStore) GetIssue(ctx context.Context, id string) (domain.Issue, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, repository_id, external_number, title, body, url, state, source, created_at, updated_at
		FROM issues
		WHERE id = $1
	`, id)
	return scanIssue(row)
}

func (p *PostgresStore) CreateTask(ctx context.Context, task domain.Task) (domain.Task, error) {
	if task.ID == "" {
		task.ID = domain.NewID("task")
	}
	if task.Status == "" {
		task.Status = domain.TaskQueued
	}
	if task.AutonomyMode == "" {
		task.AutonomyMode = domain.AutonomyRequirePlanApproval
	}
	if task.MaxRepairAttempts <= 0 {
		task.MaxRepairAttempts = 2
	}

	row := p.pool.QueryRow(ctx, `
		INSERT INTO tasks (
			id, repository_id, issue_id, workflow_run_id, parent_task_id, pr_number,
			title, description, status, autonomy_mode, origin_trigger_id, recursion_depth,
			branch_name, agent_provider, agent_model, planner_model, reviewer_model,
			priority, max_repair_attempts, repair_attempts
		)
		VALUES (
			$1, $2, NULLIF($3, ''), NULLIF($4, ''), NULLIF($5, ''), $6,
			$7, $8, $9, $10, NULLIF($11, ''), $12,
			$13, $14, $15, $16, $17,
			$18, $19, $20
		)
		RETURNING id, repository_id, issue_id, workflow_run_id, parent_task_id, pr_number,
			title, description, status, autonomy_mode, origin_trigger_id, recursion_depth,
			branch_name, agent_provider, agent_model, planner_model, reviewer_model,
			priority, max_repair_attempts, repair_attempts, created_at, updated_at
	`,
		task.ID,
		task.RepositoryID,
		task.IssueID,
		task.WorkflowRunID,
		task.ParentTaskID,
		task.PRNumber,
		task.Title,
		task.Description,
		string(task.Status),
		string(task.AutonomyMode),
		task.OriginTriggerID,
		task.RecursionDepth,
		task.BranchName,
		task.AgentProvider,
		task.AgentModel,
		task.PlannerModel,
		task.ReviewerModel,
		task.Priority,
		task.MaxRepairAttempts,
		task.RepairAttempts,
	)
	return scanTask(row)
}

func (p *PostgresStore) GetTask(ctx context.Context, id string) (domain.Task, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, repository_id, issue_id, workflow_run_id, parent_task_id, pr_number,
			title, description, status, autonomy_mode, origin_trigger_id, recursion_depth,
			branch_name, agent_provider, agent_model, planner_model, reviewer_model,
			priority, max_repair_attempts, repair_attempts, created_at, updated_at
		FROM tasks
		WHERE id = $1
	`, id)
	return scanTask(row)
}

func (p *PostgresStore) ListTasks(ctx context.Context, filter TaskFilter) ([]domain.Task, error) {
	limit := filter.Limit
	if limit <= 0 {
		limit = 50
	}

	rows, err := p.pool.Query(ctx, `
		SELECT id, repository_id, issue_id, workflow_run_id, parent_task_id, pr_number,
			title, description, status, autonomy_mode, origin_trigger_id, recursion_depth,
			branch_name, agent_provider, agent_model, planner_model, reviewer_model,
			priority, max_repair_attempts, repair_attempts, created_at, updated_at
		FROM tasks
		WHERE ($1 = '' OR repository_id = $1)
		  AND ($2 = '' OR status = $2)
		ORDER BY created_at DESC
		LIMIT $3
	`, filter.RepositoryID, string(filter.Status), limit)
	if err != nil {
		return nil, fmt.Errorf("listing tasks: %w", err)
	}
	defer rows.Close()

	tasks := []domain.Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating tasks: %w", err)
	}
	return tasks, nil
}

func (p *PostgresStore) AttachTaskWorkflowRun(ctx context.Context, taskID, workflowRunID string) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE tasks
		SET workflow_run_id = $2, updated_at = NOW()
		WHERE id = $1
	`, taskID, workflowRunID)
	if err != nil {
		return fmt.Errorf("attaching workflow run to task %s: %w", taskID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) UpdateTaskStatus(
	ctx context.Context,
	taskID string,
	next domain.TaskStatus,
) (domain.Task, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return domain.Task{}, fmt.Errorf("beginning task transition tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	current, err := scanTask(tx.QueryRow(ctx, `
		SELECT id, repository_id, issue_id, workflow_run_id, parent_task_id, pr_number,
			title, description, status, autonomy_mode, origin_trigger_id, recursion_depth,
			branch_name, agent_provider, agent_model, planner_model, reviewer_model,
			priority, max_repair_attempts, repair_attempts, created_at, updated_at
		FROM tasks
		WHERE id = $1
		FOR UPDATE
	`, taskID))
	if err != nil {
		return domain.Task{}, err
	}

	if current.Status == next {
		return current, tx.Commit(ctx)
	}
	if !domain.CanTransitionTask(current.Status, next) {
		return domain.Task{}, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, current.Status, next)
	}

	updated, err := scanTask(tx.QueryRow(ctx, `
		UPDATE tasks
		SET status = $2, updated_at = NOW()
		WHERE id = $1
		RETURNING id, repository_id, issue_id, workflow_run_id, parent_task_id, pr_number,
			title, description, status, autonomy_mode, origin_trigger_id, recursion_depth,
			branch_name, agent_provider, agent_model, planner_model, reviewer_model,
			priority, max_repair_attempts, repair_attempts, created_at, updated_at
	`, taskID, string(next)))
	if err != nil {
		return domain.Task{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Task{}, fmt.Errorf("committing task transition: %w", err)
	}
	return updated, nil
}

func (p *PostgresStore) CreateImplementationPlan(
	ctx context.Context,
	plan domain.ImplementationPlanRecord,
) (domain.ImplementationPlanRecord, error) {
	if plan.ID == "" {
		plan.ID = domain.NewID("plan")
	}
	if plan.Status == "" {
		plan.Status = domain.PlanPendingApproval
	}

	planRaw, err := json.Marshal(plan.Plan)
	if err != nil {
		return domain.ImplementationPlanRecord{}, fmt.Errorf("marshaling implementation plan: %w", err)
	}

	row := p.pool.QueryRow(ctx, `
		INSERT INTO implementation_plans (
			id, task_id, workflow_run_id, version, status, plan_json,
			context_summary_json, provider, model, input_tokens, output_tokens
		)
		VALUES (
			$1, $2, NULLIF($3, ''),
			COALESCE(NULLIF($4, 0), (SELECT COALESCE(MAX(version), 0) + 1 FROM implementation_plans WHERE task_id = $2)),
			$5, $6, $7, $8, $9, $10, $11
		)
		RETURNING id, task_id, workflow_run_id, version, status, plan_json,
			context_summary_json, provider, model, input_tokens, output_tokens,
			reviewed_by, review_comment, reviewed_at, created_at
	`,
		plan.ID,
		plan.TaskID,
		plan.WorkflowRunID,
		plan.Version,
		string(plan.Status),
		planRaw,
		nullableJSON(plan.ContextSummaryJSON),
		plan.Provider,
		plan.Model,
		plan.InputTokens,
		plan.OutputTokens,
	)
	return scanImplementationPlan(row)
}

func (p *PostgresStore) GetLatestImplementationPlan(
	ctx context.Context,
	taskID string,
) (domain.ImplementationPlanRecord, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, task_id, workflow_run_id, version, status, plan_json,
			context_summary_json, provider, model, input_tokens, output_tokens,
			reviewed_by, review_comment, reviewed_at, created_at
		FROM implementation_plans
		WHERE task_id = $1
		ORDER BY version DESC
		LIMIT 1
	`, taskID)
	return scanImplementationPlan(row)
}

func (p *PostgresStore) UpdateImplementationPlanDecision(
	ctx context.Context,
	planID string,
	status domain.PlanStatus,
	reviewer string,
	comment string,
) (domain.ImplementationPlanRecord, error) {
	row := p.pool.QueryRow(ctx, `
		UPDATE implementation_plans
		SET status = $2, reviewed_by = $3, review_comment = $4, reviewed_at = NOW()
		WHERE id = $1
		RETURNING id, task_id, workflow_run_id, version, status, plan_json,
			context_summary_json, provider, model, input_tokens, output_tokens,
			reviewed_by, review_comment, reviewed_at, created_at
	`, planID, string(status), reviewer, comment)
	return scanImplementationPlan(row)
}

func scanIssue(row rowScanner) (domain.Issue, error) {
	var iss domain.Issue
	err := row.Scan(
		&iss.ID,
		&iss.RepositoryID,
		&iss.ExternalNumber,
		&iss.Title,
		&iss.Body,
		&iss.URL,
		&iss.State,
		&iss.Source,
		&iss.CreatedAt,
		&iss.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Issue{}, ErrNotFound
	}
	if err != nil {
		return domain.Issue{}, fmt.Errorf("scanning issue: %w", err)
	}
	return iss, nil
}

func scanTask(row rowScanner) (domain.Task, error) {
	var task domain.Task
	var issueID *string
	var workflowRunID *string
	var parentTaskID *string
	var originTriggerID *string
	var statusStr string
	var autonomyStr string

	err := row.Scan(
		&task.ID,
		&task.RepositoryID,
		&issueID,
		&workflowRunID,
		&parentTaskID,
		&task.PRNumber,
		&task.Title,
		&task.Description,
		&statusStr,
		&autonomyStr,
		&originTriggerID,
		&task.RecursionDepth,
		&task.BranchName,
		&task.AgentProvider,
		&task.AgentModel,
		&task.PlannerModel,
		&task.ReviewerModel,
		&task.Priority,
		&task.MaxRepairAttempts,
		&task.RepairAttempts,
		&task.CreatedAt,
		&task.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Task{}, ErrNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("scanning task: %w", err)
	}
	if issueID != nil {
		task.IssueID = *issueID
	}
	if workflowRunID != nil {
		task.WorkflowRunID = *workflowRunID
	}
	if parentTaskID != nil {
		task.ParentTaskID = *parentTaskID
	}
	if originTriggerID != nil {
		task.OriginTriggerID = *originTriggerID
	}
	task.Status = domain.TaskStatus(statusStr)
	task.AutonomyMode = domain.AutonomyMode(autonomyStr)
	if task.AutonomyMode == "" {
		task.AutonomyMode = domain.AutonomyRequirePlanApproval
	}
	return task, nil
}

func scanImplementationPlan(row rowScanner) (domain.ImplementationPlanRecord, error) {
	var rec domain.ImplementationPlanRecord
	var workflowRunID *string
	var statusStr string
	var planRaw []byte

	err := row.Scan(
		&rec.ID,
		&rec.TaskID,
		&workflowRunID,
		&rec.Version,
		&statusStr,
		&planRaw,
		&rec.ContextSummaryJSON,
		&rec.Provider,
		&rec.Model,
		&rec.InputTokens,
		&rec.OutputTokens,
		&rec.ReviewedBy,
		&rec.ReviewComment,
		&rec.ReviewedAt,
		&rec.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ImplementationPlanRecord{}, ErrNotFound
	}
	if err != nil {
		return domain.ImplementationPlanRecord{}, fmt.Errorf("scanning implementation plan: %w", err)
	}
	if workflowRunID != nil {
		rec.WorkflowRunID = *workflowRunID
	}
	rec.Status = domain.PlanStatus(statusStr)
	if err := json.Unmarshal(planRaw, &rec.Plan); err != nil {
		return domain.ImplementationPlanRecord{}, fmt.Errorf("decoding implementation plan_json: %w", err)
	}
	return rec, nil
}
