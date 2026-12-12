package store

import (
	"context"
	"fmt"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (p *PostgresStore) UpdateRepositoryPolicy(
	ctx context.Context,
	repoID string,
	policy domain.RepoPolicy,
) (domain.Repository, error) {
	row := p.pool.QueryRow(ctx, `
		UPDATE repositories
		SET
			max_concurrent_tasks = CASE WHEN $2 > 0 THEN $2 ELSE max_concurrent_tasks END,
			default_max_repairs = CASE WHEN $3 >= 0 THEN $3 ELSE default_max_repairs END,
			default_agent_provider = $4,
			default_agent_model = $5,
			default_planner_model = $6,
			default_reviewer_model = $7,
			updated_at = NOW()
		WHERE id = $1
		RETURNING id, project_id, owner, name, full_name, clone_url, default_branch,
			mirror_path, onboarding_status, baseline_status, max_concurrent_tasks, default_max_repairs,
			default_agent_provider, default_agent_model, default_planner_model, default_reviewer_model,
			profile_json, override_config_json, last_onboarded_at, created_at, updated_at
	`,
		repoID,
		policy.MaxConcurrentTasks,
		policy.DefaultMaxRepairs,
		policy.DefaultAgentProvider,
		policy.DefaultAgentModel,
		policy.DefaultPlannerModel,
		policy.DefaultReviewerModel,
	)
	return scanRepository(row)
}

func (p *PostgresStore) ListExpiredWorkspaces(
	ctx context.Context,
	readyCutoff time.Time,
	failedCutoff time.Time,
) ([]domain.Workspace, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, repository_id, workflow_run_id, path, branch_name, base_sha, status, created_at, cleaned_at
		FROM workspaces
		WHERE (status = 'failed' AND created_at < $1)
		   OR (status = 'ready' AND created_at < $2)
		ORDER BY created_at ASC
		LIMIT 100
	`, failedCutoff, readyCutoff)
	if err != nil {
		return nil, fmt.Errorf("listing expired workspaces: %w", err)
	}
	defer rows.Close()

	out := []domain.Workspace{}
	for rows.Next() {
		var ws domain.Workspace
		var wfID *string
		var statusStr string
		if err := rows.Scan(
			&ws.ID,
			&ws.RepositoryID,
			&wfID,
			&ws.Path,
			&ws.BranchName,
			&ws.BaseSHA,
			&statusStr,
			&ws.CreatedAt,
			&ws.CleanedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning expired workspace: %w", err)
		}
		if wfID != nil {
			ws.WorkflowRunID = *wfID
		}
		ws.Status = domain.WorkspaceStatus(statusStr)
		out = append(out, ws)
	}
	return out, rows.Err()
}

func (p *PostgresStore) ComputeMetrics(ctx context.Context) (domain.FactoryMetrics, error) {
	var m domain.FactoryMetrics

	if err := p.pool.QueryRow(ctx, `SELECT COUNT(*) FROM repositories`).Scan(&m.TotalRepositories); err != nil {
		return domain.FactoryMetrics{}, fmt.Errorf("counting repositories: %w", err)
	}

	var totalRepairs int
	var firstPass int
	err := p.pool.QueryRow(ctx, `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE status = 'pr_created'),
			COUNT(*) FILTER (WHERE status = 'needs_human'),
			COUNT(*) FILTER (WHERE status = 'failed'),
			COUNT(*) FILTER (WHERE status = 'rejected'),
			COALESCE(SUM(repair_attempts), 0),
			COUNT(*) FILTER (WHERE status = 'pr_created' AND repair_attempts = 0)
		FROM tasks
	`).Scan(
		&m.TotalTasks,
		&m.PRCreatedCount,
		&m.NeedsHumanCount,
		&m.FailedCount,
		&m.RejectedCount,
		&totalRepairs,
		&firstPass,
	)
	if err != nil {
		return domain.FactoryMetrics{}, fmt.Errorf("aggregating task metrics: %w", err)
	}

	var passedVerifications int
	err = p.pool.QueryRow(ctx, `
		SELECT
			COUNT(*),
			COUNT(*) FILTER (WHERE status = 'passed')
		FROM verification_runs
	`).Scan(&m.VerificationRunsTotal, &passedVerifications)
	if err != nil {
		return domain.FactoryMetrics{}, fmt.Errorf("aggregating verification metrics: %w", err)
	}

	if err := p.pool.QueryRow(ctx, `SELECT COALESCE(SUM(estimated_cost_usd), 0) FROM agent_runs`).Scan(&m.TotalEstimatedCostUSD); err != nil {
		return domain.FactoryMetrics{}, fmt.Errorf("aggregating cost metrics: %w", err)
	}

	_ = p.pool.QueryRow(ctx, `
		SELECT COALESCE(AVG(EXTRACT(EPOCH FROM (pr.created_at - t.created_at))), 0)
		FROM pull_requests pr
		JOIN tasks t ON t.id = pr.task_id
	`).Scan(&m.AvgTimeToPRSeconds)

	if m.TotalTasks > 0 {
		m.IssueToPRCompletionRate = float64(m.PRCreatedCount) / float64(m.TotalTasks)
		m.AvgRepairAttemptsPerTask = float64(totalRepairs) / float64(m.TotalTasks)
	}
	if m.VerificationRunsTotal > 0 {
		m.VerificationPassRate = float64(passedVerifications) / float64(m.VerificationRunsTotal)
	}
	if m.PRCreatedCount > 0 {
		m.FirstPassVerificationRate = float64(firstPass) / float64(m.PRCreatedCount)
		m.AvgCostPerSuccessfulTaskUSD = m.TotalEstimatedCostUSD / float64(m.PRCreatedCount)
	}

	return m, nil
}
