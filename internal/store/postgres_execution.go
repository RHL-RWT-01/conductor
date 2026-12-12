package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (p *PostgresStore) UpdateTaskBranch(ctx context.Context, taskID, branchName string) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE tasks SET branch_name = $2, updated_at = NOW() WHERE id = $1
	`, taskID, branchName)
	if err != nil {
		return fmt.Errorf("updating task branch %s: %w", taskID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) IncrementTaskRepairAttempts(ctx context.Context, taskID string) (int, error) {
	var attempts int
	err := p.pool.QueryRow(ctx, `
		UPDATE tasks
		SET repair_attempts = repair_attempts + 1, updated_at = NOW()
		WHERE id = $1
		RETURNING repair_attempts
	`, taskID).Scan(&attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, fmt.Errorf("incrementing repair attempts for %s: %w", taskID, err)
	}
	return attempts, nil
}

func (p *PostgresStore) UpsertAgentRun(ctx context.Context, run domain.AgentRun) (domain.AgentRun, error) {
	if run.ID == "" {
		run.ID = domain.NewID("arun")
	}
	if run.ChangedFiles == nil {
		run.ChangedFiles = []string{}
	}
	if run.Commits == nil {
		run.Commits = []string{}
	}
	changedRaw, err := json.Marshal(run.ChangedFiles)
	if err != nil {
		return domain.AgentRun{}, fmt.Errorf("marshaling changed files: %w", err)
	}
	commitsRaw, err := json.Marshal(run.Commits)
	if err != nil {
		return domain.AgentRun{}, fmt.Errorf("marshaling commits: %w", err)
	}

	err = p.pool.QueryRow(ctx, `
		INSERT INTO agent_runs (
			id, idempotency_key, task_id, workflow_run_id, workspace_id, phase, attempt,
			provider, model, status, summary, changed_files_json, commits_json,
			input_tokens, output_tokens, estimated_cost_usd, duration_ms, raw_log_uri, error_message
		)
		VALUES (
			$1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), $6, $7,
			$8, $9, $10, $11, $12, $13,
			$14, $15, $16, $17, $18, $19
		)
		ON CONFLICT (idempotency_key) DO UPDATE SET
			status = EXCLUDED.status,
			summary = EXCLUDED.summary,
			changed_files_json = EXCLUDED.changed_files_json,
			commits_json = EXCLUDED.commits_json,
			input_tokens = EXCLUDED.input_tokens,
			output_tokens = EXCLUDED.output_tokens,
			estimated_cost_usd = EXCLUDED.estimated_cost_usd,
			duration_ms = EXCLUDED.duration_ms,
			raw_log_uri = EXCLUDED.raw_log_uri,
			error_message = EXCLUDED.error_message
		RETURNING id, created_at
	`,
		run.ID,
		run.IdempotencyKey,
		run.TaskID,
		run.WorkflowRunID,
		run.WorkspaceID,
		run.Phase,
		run.Attempt,
		run.Provider,
		run.Model,
		run.Status,
		run.Summary,
		changedRaw,
		commitsRaw,
		run.InputTokens,
		run.OutputTokens,
		run.EstimatedCostUSD,
		run.DurationMS,
		run.RawLogURI,
		run.ErrorMessage,
	).Scan(&run.ID, &run.CreatedAt)
	if err != nil {
		return domain.AgentRun{}, fmt.Errorf("upserting agent run: %w", err)
	}
	return run, nil
}

func (p *PostgresStore) ListAgentRunsByTask(ctx context.Context, taskID string) ([]domain.AgentRun, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, idempotency_key, task_id, workflow_run_id, workspace_id, phase, attempt,
			provider, model, status, summary, changed_files_json, commits_json,
			input_tokens, output_tokens, estimated_cost_usd, duration_ms, raw_log_uri, error_message, created_at
		FROM agent_runs
		WHERE task_id = $1
		ORDER BY created_at ASC
	`, taskID)
	if err != nil {
		return nil, fmt.Errorf("listing agent runs for task %s: %w", taskID, err)
	}
	defer rows.Close()

	runs := []domain.AgentRun{}
	for rows.Next() {
		var r domain.AgentRun
		var wfID *string
		var wsID *string
		var changedRaw []byte
		var commitsRaw []byte

		if err := rows.Scan(
			&r.ID,
			&r.IdempotencyKey,
			&r.TaskID,
			&wfID,
			&wsID,
			&r.Phase,
			&r.Attempt,
			&r.Provider,
			&r.Model,
			&r.Status,
			&r.Summary,
			&changedRaw,
			&commitsRaw,
			&r.InputTokens,
			&r.OutputTokens,
			&r.EstimatedCostUSD,
			&r.DurationMS,
			&r.RawLogURI,
			&r.ErrorMessage,
			&r.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning agent run: %w", err)
		}
		if wfID != nil {
			r.WorkflowRunID = *wfID
		}
		if wsID != nil {
			r.WorkspaceID = *wsID
		}
		r.ChangedFiles = []string{}
		r.Commits = []string{}
		_ = json.Unmarshal(changedRaw, &r.ChangedFiles)
		_ = json.Unmarshal(commitsRaw, &r.Commits)
		runs = append(runs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating agent runs: %w", err)
	}
	return runs, nil
}

func (p *PostgresStore) ListVerificationRunsByTask(ctx context.Context, taskID string) ([]domain.VerificationRun, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, idempotency_key, repository_id, workflow_run_id, task_id,
			kind, status, head_sha, report_json, created_at
		FROM verification_runs
		WHERE task_id = $1
		ORDER BY created_at ASC
	`, taskID)
	if err != nil {
		return nil, fmt.Errorf("listing verification runs for task %s: %w", taskID, err)
	}
	defer rows.Close()

	runs := []domain.VerificationRun{}
	for rows.Next() {
		var r domain.VerificationRun
		var wfID *string
		var tID *string
		var statusStr string
		var reportRaw []byte
		if err := rows.Scan(
			&r.ID,
			&r.IdempotencyKey,
			&r.RepositoryID,
			&wfID,
			&tID,
			&r.Kind,
			&statusStr,
			&r.HeadSHA,
			&reportRaw,
			&r.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning verification run: %w", err)
		}
		if wfID != nil {
			r.WorkflowRunID = *wfID
		}
		if tID != nil {
			r.TaskID = *tID
		}
		r.Status = contracts.VerificationStatus(statusStr)
		if err := json.Unmarshal(reportRaw, &r.Report); err != nil {
			return nil, fmt.Errorf("decoding verification report: %w", err)
		}
		runs = append(runs, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating verification runs: %w", err)
	}
	return runs, nil
}

func (p *PostgresStore) UpsertReview(ctx context.Context, rev domain.ReviewRecord) (domain.ReviewRecord, error) {
	if rev.ID == "" {
		rev.ID = domain.NewID("rev")
	}
	reportRaw, err := json.Marshal(rev.Report)
	if err != nil {
		return domain.ReviewRecord{}, fmt.Errorf("marshaling review report: %w", err)
	}

	err = p.pool.QueryRow(ctx, `
		INSERT INTO reviews (id, idempotency_key, task_id, workflow_run_id, verdict, provider, model, report_json)
		VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, $7, $8)
		ON CONFLICT (idempotency_key) DO UPDATE SET
			verdict = EXCLUDED.verdict,
			provider = EXCLUDED.provider,
			model = EXCLUDED.model,
			report_json = EXCLUDED.report_json
		RETURNING id, created_at
	`,
		rev.ID,
		rev.IdempotencyKey,
		rev.TaskID,
		rev.WorkflowRunID,
		rev.Verdict,
		rev.Provider,
		rev.Model,
		reportRaw,
	).Scan(&rev.ID, &rev.CreatedAt)
	if err != nil {
		return domain.ReviewRecord{}, fmt.Errorf("upserting review: %w", err)
	}
	return rev, nil
}

func (p *PostgresStore) GetLatestReviewByTask(ctx context.Context, taskID string) (domain.ReviewRecord, error) {
	var rev domain.ReviewRecord
	var wfID *string
	var reportRaw []byte
	err := p.pool.QueryRow(ctx, `
		SELECT id, idempotency_key, task_id, workflow_run_id, verdict, provider, model, report_json, created_at
		FROM reviews
		WHERE task_id = $1
		ORDER BY created_at DESC
		LIMIT 1
	`, taskID).Scan(
		&rev.ID,
		&rev.IdempotencyKey,
		&rev.TaskID,
		&wfID,
		&rev.Verdict,
		&rev.Provider,
		&rev.Model,
		&reportRaw,
		&rev.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ReviewRecord{}, ErrNotFound
	}
	if err != nil {
		return domain.ReviewRecord{}, fmt.Errorf("fetching review for task %s: %w", taskID, err)
	}
	if wfID != nil {
		rev.WorkflowRunID = *wfID
	}
	if err := json.Unmarshal(reportRaw, &rev.Report); err != nil {
		return domain.ReviewRecord{}, fmt.Errorf("decoding review report: %w", err)
	}
	return rev, nil
}

func (p *PostgresStore) UpsertPullRequest(ctx context.Context, pr domain.PullRequestRecord) (domain.PullRequestRecord, error) {
	if pr.ID == "" {
		pr.ID = domain.NewID("pr")
	}
	err := p.pool.QueryRow(ctx, `
		INSERT INTO pull_requests (
			id, idempotency_key, repository_id, task_id, workflow_run_id,
			pr_number, url, head_branch, base_branch, head_sha, state, draft
		)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (idempotency_key) DO UPDATE SET
			pr_number = EXCLUDED.pr_number,
			url = EXCLUDED.url,
			head_sha = EXCLUDED.head_sha,
			state = EXCLUDED.state,
			draft = EXCLUDED.draft
		RETURNING id, created_at
	`,
		pr.ID,
		pr.IdempotencyKey,
		pr.RepositoryID,
		pr.TaskID,
		pr.WorkflowRunID,
		pr.PRNumber,
		pr.URL,
		pr.HeadBranch,
		pr.BaseBranch,
		pr.HeadSHA,
		pr.State,
		pr.Draft,
	).Scan(&pr.ID, &pr.CreatedAt)
	if err != nil {
		return domain.PullRequestRecord{}, fmt.Errorf("upserting pull request: %w", err)
	}
	return pr, nil
}

func (p *PostgresStore) GetPullRequestByTask(ctx context.Context, taskID string) (domain.PullRequestRecord, error) {
	var pr domain.PullRequestRecord
	var wfID *string
	err := p.pool.QueryRow(ctx, `
		SELECT id, idempotency_key, repository_id, task_id, workflow_run_id,
			pr_number, url, head_branch, base_branch, head_sha, state, draft, created_at
		FROM pull_requests
		WHERE task_id = $1
		ORDER BY created_at DESC
		LIMIT 1
	`, taskID).Scan(
		&pr.ID,
		&pr.IdempotencyKey,
		&pr.RepositoryID,
		&pr.TaskID,
		&wfID,
		&pr.PRNumber,
		&pr.URL,
		&pr.HeadBranch,
		&pr.BaseBranch,
		&pr.HeadSHA,
		&pr.State,
		&pr.Draft,
		&pr.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.PullRequestRecord{}, ErrNotFound
	}
	if err != nil {
		return domain.PullRequestRecord{}, fmt.Errorf("fetching pull request for task %s: %w", taskID, err)
	}
	if wfID != nil {
		pr.WorkflowRunID = *wfID
	}
	return pr, nil
}
