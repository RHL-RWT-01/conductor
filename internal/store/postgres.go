package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
	"github.com/rahul-rawat/engineering-factory/migrations"
)

var _ Store = (*PostgresStore)(nil)

// PostgresStore persists domain entities and durable workflow state in PostgreSQL.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// NewPostgresStore connects to PostgreSQL and verifies connectivity.
func NewPostgresStore(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parsing DATABASE_URL: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MinConns = 1

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("creating postgres pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("pinging postgres: %w", err)
	}

	return &PostgresStore{pool: pool}, nil
}

func (p *PostgresStore) Close() {
	p.pool.Close()
}

// RunMigrations applies embedded SQL migrations in lexical order once per version.
func (p *PostgresStore) RunMigrations(ctx context.Context) error {
	_, err := p.pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	if err != nil {
		return fmt.Errorf("ensuring schema_migrations table: %w", err)
	}

	entries, err := fs.ReadDir(migrations.FS, ".")
	if err != nil {
		return fmt.Errorf("reading embedded migrations: %w", err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".sql") {
			names = append(names, entry.Name())
		}
	}
	slices.Sort(names)

	for _, name := range names {
		var alreadyApplied bool
		err := p.pool.QueryRow(
			ctx,
			`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`,
			name,
		).Scan(&alreadyApplied)
		if err != nil {
			return fmt.Errorf("checking migration %s: %w", name, err)
		}
		if alreadyApplied {
			continue
		}

		sqlBytes, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			return fmt.Errorf("reading migration %s: %w", name, err)
		}

		tx, err := p.pool.Begin(ctx)
		if err != nil {
			return fmt.Errorf("beginning migration %s tx: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(sqlBytes)); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("applying migration %s: %w", name, err)
		}
		if _, err := tx.Exec(
			ctx,
			`INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT (version) DO NOTHING`,
			name,
		); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("recording migration %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("committing migration %s: %w", name, err)
		}
	}

	return nil
}

func (p *PostgresStore) EnsureDefaultProject(ctx context.Context) (domain.Project, error) {
	id := domain.NewID("proj")
	var proj domain.Project
	err := p.pool.QueryRow(ctx, `
		INSERT INTO projects (id, name, description)
		VALUES ($1, 'default', 'Default local Engineering Factory project')
		ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
		RETURNING id, name, description, created_at, updated_at
	`, id).Scan(
		&proj.ID,
		&proj.Name,
		&proj.Description,
		&proj.CreatedAt,
		&proj.UpdatedAt,
	)
	if err != nil {
		return domain.Project{}, fmt.Errorf("ensuring default project: %w", err)
	}
	return proj, nil
}

func (p *PostgresStore) UpsertRepository(ctx context.Context, repo domain.Repository) (domain.Repository, error) {
	if repo.ID == "" {
		repo.ID = domain.NewID("repo")
	}
	if repo.OnboardingStatus == "" {
		repo.OnboardingStatus = domain.OnboardingPending
	}
	if repo.BaselineStatus == "" {
		repo.BaselineStatus = domain.BaselineNotRun
	}

	var overrideRaw []byte
	if repo.OverrideConfig != nil {
		var err error
		overrideRaw, err = json.Marshal(repo.OverrideConfig)
		if err != nil {
			return domain.Repository{}, fmt.Errorf("marshaling override config: %w", err)
		}
	}

	row := p.pool.QueryRow(ctx, `
		INSERT INTO repositories (
			id, project_id, owner, name, full_name, clone_url, default_branch,
			onboarding_status, baseline_status, override_config_json
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (full_name) DO UPDATE SET
			clone_url = EXCLUDED.clone_url,
			default_branch = EXCLUDED.default_branch,
			onboarding_status = EXCLUDED.onboarding_status,
			override_config_json = COALESCE(EXCLUDED.override_config_json, repositories.override_config_json),
			updated_at = NOW()
		RETURNING id, project_id, owner, name, full_name, clone_url, default_branch,
			mirror_path, onboarding_status, baseline_status, max_concurrent_tasks, default_max_repairs,
			default_agent_provider, default_agent_model, default_planner_model, default_reviewer_model,
			profile_json, override_config_json, last_onboarded_at, created_at, updated_at
	`,
		repo.ID,
		repo.ProjectID,
		repo.Owner,
		repo.Name,
		repo.FullName,
		repo.CloneURL,
		repo.DefaultBranch,
		string(repo.OnboardingStatus),
		string(repo.BaselineStatus),
		nullableJSON(overrideRaw),
	)

	return scanRepository(row)
}

func (p *PostgresStore) GetRepository(ctx context.Context, id string) (domain.Repository, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, owner, name, full_name, clone_url, default_branch,
			mirror_path, onboarding_status, baseline_status, max_concurrent_tasks, default_max_repairs,
			default_agent_provider, default_agent_model, default_planner_model, default_reviewer_model,
			profile_json, override_config_json, last_onboarded_at, created_at, updated_at
		FROM repositories
		WHERE id = $1
	`, id)
	return scanRepository(row)
}

func (p *PostgresStore) GetRepositoryBySlug(ctx context.Context, fullName string) (domain.Repository, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, project_id, owner, name, full_name, clone_url, default_branch,
			mirror_path, onboarding_status, baseline_status, max_concurrent_tasks, default_max_repairs,
			default_agent_provider, default_agent_model, default_planner_model, default_reviewer_model,
			profile_json, override_config_json, last_onboarded_at, created_at, updated_at
		FROM repositories
		WHERE LOWER(full_name) = LOWER($1)
	`, fullName)
	return scanRepository(row)
}

func (p *PostgresStore) ListRepositories(ctx context.Context) ([]domain.Repository, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, project_id, owner, name, full_name, clone_url, default_branch,
			mirror_path, onboarding_status, baseline_status, max_concurrent_tasks, default_max_repairs,
			default_agent_provider, default_agent_model, default_planner_model, default_reviewer_model,
			profile_json, override_config_json, last_onboarded_at, created_at, updated_at
		FROM repositories
		ORDER BY full_name ASC
	`)
	if err != nil {
		return nil, fmt.Errorf("listing repositories: %w", err)
	}
	defer rows.Close()

	repos := []domain.Repository{}
	for rows.Next() {
		repo, err := scanRepository(rows)
		if err != nil {
			return nil, err
		}
		repos = append(repos, repo)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating repositories: %w", err)
	}
	return repos, nil
}

func (p *PostgresStore) UpdateRepositoryOnboarding(
	ctx context.Context,
	update RepositoryOnboardingUpdate,
) (domain.Repository, error) {
	var profileRaw []byte
	if update.Profile != nil {
		var err error
		profileRaw, err = json.Marshal(update.Profile)
		if err != nil {
			return domain.Repository{}, fmt.Errorf("marshaling repo profile: %w", err)
		}
	}

	row := p.pool.QueryRow(ctx, `
		UPDATE repositories
		SET
			mirror_path = CASE WHEN $2 <> '' THEN $2 ELSE mirror_path END,
			onboarding_status = CASE WHEN $3 <> '' THEN $3 ELSE onboarding_status END,
			baseline_status = CASE WHEN $4 <> '' THEN $4 ELSE baseline_status END,
			profile_json = COALESCE($5, profile_json),
			last_onboarded_at = COALESCE($6, last_onboarded_at),
			updated_at = NOW()
		WHERE id = $1
		RETURNING id, project_id, owner, name, full_name, clone_url, default_branch,
			mirror_path, onboarding_status, baseline_status, max_concurrent_tasks, default_max_repairs,
			default_agent_provider, default_agent_model, default_planner_model, default_reviewer_model,
			profile_json, override_config_json, last_onboarded_at, created_at, updated_at
	`,
		update.RepositoryID,
		update.MirrorPath,
		string(update.OnboardingStatus),
		string(update.BaselineStatus),
		nullableJSON(profileRaw),
		update.LastOnboardedAt,
	)

	return scanRepository(row)
}

func (p *PostgresStore) EnqueueWorkflowRun(ctx context.Context, run domain.WorkflowRun) (domain.WorkflowRun, error) {
	if run.ID == "" {
		run.ID = domain.NewID("wfr")
	}
	if run.Status == "" {
		run.Status = domain.WorkflowPending
	}
	if run.MaxAttempts <= 0 {
		run.MaxAttempts = 3
	}
	if len(run.InputJSON) == 0 {
		run.InputJSON = []byte("{}")
	}
	if run.NextRunAt.IsZero() {
		run.NextRunAt = time.Now().UTC()
	}

	row := p.pool.QueryRow(ctx, `
		INSERT INTO workflow_runs (
			id, kind, repository_id, task_id, status, priority, input_json, max_attempts, next_run_at
		)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''), $5, $6, $7, $8, $9)
		RETURNING id, kind, repository_id, task_id, status, current_step, priority, input_json, output_json,
			attempt, max_attempts, next_run_at, lease_owner, lease_expires_at,
			cancel_requested, error_message, started_at, updated_at, completed_at
	`,
		run.ID,
		run.Kind,
		run.RepositoryID,
		run.TaskID,
		string(run.Status),
		run.Priority,
		run.InputJSON,
		run.MaxAttempts,
		run.NextRunAt,
	)
	return scanWorkflowRun(row)
}

func (p *PostgresStore) GetWorkflowRun(ctx context.Context, id string) (domain.WorkflowRun, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, kind, repository_id, task_id, status, current_step, priority, input_json, output_json,
			attempt, max_attempts, next_run_at, lease_owner, lease_expires_at,
			cancel_requested, error_message, started_at, updated_at, completed_at
		FROM workflow_runs
		WHERE id = $1
	`, id)
	return scanWorkflowRun(row)
}

func (p *PostgresStore) ListWorkflowRuns(ctx context.Context, limit int) ([]domain.WorkflowRun, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, kind, repository_id, task_id, status, current_step, priority, input_json, output_json,
			attempt, max_attempts, next_run_at, lease_owner, lease_expires_at,
			cancel_requested, error_message, started_at, updated_at, completed_at
		FROM workflow_runs
		ORDER BY started_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("listing workflow runs: %w", err)
	}
	defer rows.Close()

	runs := []domain.WorkflowRun{}
	for rows.Next() {
		run, err := scanWorkflowRun(rows)
		if err != nil {
			return nil, err
		}
		runs = append(runs, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating workflow runs: %w", err)
	}
	return runs, nil
}

// ClaimNextWorkflowRun atomically claims one ready pending run or expired-lease running run
// using FOR UPDATE SKIP LOCKED while respecting priority and per-repository concurrency limits.
func (p *PostgresStore) ClaimNextWorkflowRun(
	ctx context.Context,
	workerID string,
	leaseDuration time.Duration,
) (domain.WorkflowRun, bool, error) {
	leaseExpires := time.Now().UTC().Add(leaseDuration)
	row := p.pool.QueryRow(ctx, `
		WITH next_run AS (
			SELECT wr.id
			FROM workflow_runs wr
			LEFT JOIN repositories r ON r.id = wr.repository_id
			WHERE (
				(wr.status = 'pending' AND wr.next_run_at <= NOW())
				OR (wr.status = 'running' AND wr.lease_expires_at IS NOT NULL AND wr.lease_expires_at < NOW())
			)
			AND (
				wr.repository_id IS NULL
				OR (
					SELECT COUNT(*)
					FROM workflow_runs active
					WHERE active.repository_id = wr.repository_id
					  AND active.status = 'running'
					  AND (active.lease_expires_at IS NULL OR active.lease_expires_at >= NOW())
				) < COALESCE(r.max_concurrent_tasks, 1)
			)
			ORDER BY wr.priority DESC, wr.next_run_at ASC, wr.started_at ASC
			FOR UPDATE OF wr SKIP LOCKED
			LIMIT 1
		)
		UPDATE workflow_runs wr
		SET
			status = 'running',
			lease_owner = $1,
			lease_expires_at = $2,
			attempt = wr.attempt + 1,
			updated_at = NOW()
		FROM next_run
		WHERE wr.id = next_run.id
		RETURNING wr.id, wr.kind, wr.repository_id, wr.task_id, wr.status, wr.current_step, wr.priority,
			wr.input_json, wr.output_json, wr.attempt, wr.max_attempts, wr.next_run_at,
			wr.lease_owner, wr.lease_expires_at, wr.cancel_requested, wr.error_message,
			wr.started_at, wr.updated_at, wr.completed_at
	`, workerID, leaseExpires)

	run, err := scanWorkflowRun(row)
	if errors.Is(err, ErrNotFound) {
		return domain.WorkflowRun{}, false, nil
	}
	if err != nil {
		return domain.WorkflowRun{}, false, err
	}
	return run, true, nil
}

func (p *PostgresStore) HeartbeatWorkflowRun(
	ctx context.Context,
	runID string,
	workerID string,
	leaseDuration time.Duration,
) (bool, error) {
	leaseExpires := time.Now().UTC().Add(leaseDuration)
	var cancelRequested bool
	err := p.pool.QueryRow(ctx, `
		UPDATE workflow_runs
		SET
			lease_expires_at = CASE WHEN lease_owner = $2 AND status = 'running' THEN $3 ELSE lease_expires_at END,
			updated_at = NOW()
		WHERE id = $1
		RETURNING cancel_requested
	`, runID, workerID, leaseExpires).Scan(&cancelRequested)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("heartbeating workflow run %s: %w", runID, err)
	}
	return cancelRequested, nil
}

func (p *PostgresStore) CompleteWorkflowRun(ctx context.Context, runID string, outputJSON []byte) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET
			status = 'completed',
			output_json = $2,
			error_message = '',
			lease_owner = '',
			lease_expires_at = NULL,
			updated_at = NOW(),
			completed_at = NOW()
		WHERE id = $1
	`, runID, nullableJSON(outputJSON))
	if err != nil {
		return fmt.Errorf("completing workflow run %s: %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) FailWorkflowRun(ctx context.Context, runID, errMsg string, retryAt *time.Time) error {
	if retryAt != nil {
		tag, err := p.pool.Exec(ctx, `
			UPDATE workflow_runs
			SET
				status = 'pending',
				error_message = $2,
				next_run_at = $3,
				lease_owner = '',
				lease_expires_at = NULL,
				updated_at = NOW()
			WHERE id = $1
		`, runID, errMsg, *retryAt)
		if err != nil {
			return fmt.Errorf("scheduling retry for workflow run %s: %w", runID, err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	}

	tag, err := p.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET
			status = 'failed',
			error_message = $2,
			lease_owner = '',
			lease_expires_at = NULL,
			updated_at = NOW(),
			completed_at = NOW()
		WHERE id = $1
	`, runID, errMsg)
	if err != nil {
		return fmt.Errorf("failing workflow run %s: %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) PauseWorkflowRun(ctx context.Context, runID, waitingStep string) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET
			status = 'waiting_signal',
			current_step = $2,
			lease_owner = '',
			lease_expires_at = NULL,
			updated_at = NOW()
		WHERE id = $1
	`, runID, waitingStep)
	if err != nil {
		return fmt.Errorf("pausing workflow run %s: %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) MarkWorkflowRunCancelled(ctx context.Context, runID string) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET
			status = 'cancelled',
			cancel_requested = TRUE,
			lease_owner = '',
			lease_expires_at = NULL,
			updated_at = NOW(),
			completed_at = NOW()
		WHERE id = $1
	`, runID)
	if err != nil {
		return fmt.Errorf("cancelling workflow run %s: %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) RequestCancelWorkflowRun(ctx context.Context, runID string) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE workflow_runs
		SET
			cancel_requested = TRUE,
			status = CASE WHEN status IN ('pending', 'waiting_signal') THEN 'cancelled' ELSE status END,
			completed_at = CASE WHEN status IN ('pending', 'waiting_signal') THEN NOW() ELSE completed_at END,
			updated_at = NOW()
		WHERE id = $1
	`, runID)
	if err != nil {
		return fmt.Errorf("requesting cancellation for workflow run %s: %w", runID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) GetWorkflowStep(ctx context.Context, runID, stepName string) (domain.WorkflowStep, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, workflow_run_id, step_name, attempt, status, output_json, error_message, started_at, completed_at
		FROM workflow_steps
		WHERE workflow_run_id = $1 AND step_name = $2
	`, runID, stepName)
	return scanWorkflowStep(row)
}

func (p *PostgresStore) ListWorkflowSteps(ctx context.Context, runID string) ([]domain.WorkflowStep, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, workflow_run_id, step_name, attempt, status, output_json, error_message, started_at, completed_at
		FROM workflow_steps
		WHERE workflow_run_id = $1
		ORDER BY started_at ASC
	`, runID)
	if err != nil {
		return nil, fmt.Errorf("listing workflow steps for %s: %w", runID, err)
	}
	defer rows.Close()

	steps := []domain.WorkflowStep{}
	for rows.Next() {
		step, err := scanWorkflowStep(rows)
		if err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating workflow steps: %w", err)
	}
	return steps, nil
}

func (p *PostgresStore) RecordWorkflowStepStart(ctx context.Context, runID, stepName string) (domain.WorkflowStep, error) {
	stepID := domain.NewID("wfs")
	row := p.pool.QueryRow(ctx, `
		INSERT INTO workflow_steps (id, workflow_run_id, step_name, attempt, status)
		VALUES ($1, $2, $3, 1, 'running')
		ON CONFLICT (workflow_run_id, step_name) DO UPDATE SET
			attempt = workflow_steps.attempt + 1,
			status = 'running',
			error_message = '',
			completed_at = NULL
		RETURNING id, workflow_run_id, step_name, attempt, status, output_json, error_message, started_at, completed_at
	`, stepID, runID, stepName)

	step, err := scanWorkflowStep(row)
	if err != nil {
		return domain.WorkflowStep{}, err
	}

	_, _ = p.pool.Exec(
		ctx,
		`UPDATE workflow_runs SET current_step = $2, updated_at = NOW() WHERE id = $1`,
		runID,
		stepName,
	)
	return step, nil
}

func (p *PostgresStore) RecordWorkflowStepComplete(
	ctx context.Context,
	runID string,
	stepName string,
	outputJSON []byte,
) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE workflow_steps
		SET status = 'completed', output_json = $3, error_message = '', completed_at = NOW()
		WHERE workflow_run_id = $1 AND step_name = $2
	`, runID, stepName, nullableJSON(outputJSON))
	if err != nil {
		return fmt.Errorf("completing workflow step %s/%s: %w", runID, stepName, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) RecordWorkflowStepFailed(ctx context.Context, runID, stepName, errMsg string) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE workflow_steps
		SET status = 'failed', error_message = $3, completed_at = NOW()
		WHERE workflow_run_id = $1 AND step_name = $2
	`, runID, stepName, errMsg)
	if err != nil {
		return fmt.Errorf("recording failed step %s/%s: %w", runID, stepName, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) SendWorkflowSignal(
	ctx context.Context,
	runID string,
	signalName string,
	payloadJSON []byte,
) error {
	if len(payloadJSON) == 0 {
		payloadJSON = []byte("{}")
	}

	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("beginning signal tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sigID := domain.NewID("sig")
	if _, err := tx.Exec(ctx, `
		INSERT INTO workflow_signals (id, workflow_run_id, signal_name, payload_json)
		VALUES ($1, $2, $3, $4)
	`, sigID, runID, signalName, payloadJSON); err != nil {
		return fmt.Errorf("inserting workflow signal: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE workflow_runs
		SET
			status = CASE WHEN status = 'waiting_signal' THEN 'pending' ELSE status END,
			next_run_at = CASE WHEN status = 'waiting_signal' THEN NOW() ELSE next_run_at END,
			updated_at = NOW()
		WHERE id = $1
	`, runID); err != nil {
		return fmt.Errorf("waking waiting workflow run: %w", err)
	}

	return tx.Commit(ctx)
}

func (p *PostgresStore) ConsumeWorkflowSignal(
	ctx context.Context,
	runID string,
	signalName string,
) (domain.WorkflowSignal, bool, error) {
	var sig domain.WorkflowSignal
	err := p.pool.QueryRow(ctx, `
		WITH target AS (
			SELECT id
			FROM workflow_signals
			WHERE workflow_run_id = $1 AND signal_name = $2 AND consumed_at IS NULL
			ORDER BY created_at ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE workflow_signals ws
		SET consumed_at = NOW()
		FROM target
		WHERE ws.id = target.id
		RETURNING ws.id, ws.workflow_run_id, ws.signal_name, ws.payload_json, ws.created_at, ws.consumed_at
	`, runID, signalName).Scan(
		&sig.ID,
		&sig.WorkflowRunID,
		&sig.SignalName,
		&sig.PayloadJSON,
		&sig.CreatedAt,
		&sig.ConsumedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WorkflowSignal{}, false, nil
	}
	if err != nil {
		return domain.WorkflowSignal{}, false, fmt.Errorf("consuming workflow signal: %w", err)
	}
	return sig, true, nil
}

func (p *PostgresStore) CreateWorkspace(ctx context.Context, ws domain.Workspace) (domain.Workspace, error) {
	if ws.ID == "" {
		ws.ID = domain.NewID("ws")
	}
	err := p.pool.QueryRow(ctx, `
		INSERT INTO workspaces (id, repository_id, workflow_run_id, path, branch_name, base_sha, status)
		VALUES ($1, $2, NULLIF($3, ''), $4, $5, $6, $7)
		RETURNING created_at
	`,
		ws.ID,
		ws.RepositoryID,
		ws.WorkflowRunID,
		ws.Path,
		ws.BranchName,
		ws.BaseSHA,
		string(ws.Status),
	).Scan(&ws.CreatedAt)
	if err != nil {
		return domain.Workspace{}, fmt.Errorf("creating workspace: %w", err)
	}
	return ws, nil
}

func (p *PostgresStore) UpdateWorkspaceStatus(ctx context.Context, id string, status domain.WorkspaceStatus) error {
	var cleanedAt *time.Time
	if status == domain.WorkspaceCleaned {
		now := time.Now().UTC()
		cleanedAt = &now
	}

	tag, err := p.pool.Exec(ctx, `
		UPDATE workspaces
		SET status = $2, cleaned_at = COALESCE($3, cleaned_at)
		WHERE id = $1
	`, id, string(status), cleanedAt)
	if err != nil {
		return fmt.Errorf("updating workspace %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) UpsertVerificationRun(
	ctx context.Context,
	run domain.VerificationRun,
) (domain.VerificationRun, error) {
	if run.ID == "" {
		run.ID = domain.NewID("vrun")
	}
	reportRaw, err := json.Marshal(run.Report)
	if err != nil {
		return domain.VerificationRun{}, fmt.Errorf("marshaling verification report: %w", err)
	}

	err = p.pool.QueryRow(ctx, `
		INSERT INTO verification_runs (
			id, idempotency_key, repository_id, workflow_run_id, task_id, kind, status, head_sha, report_json
		)
		VALUES ($1, $2, $3, NULLIF($4, ''), NULLIF($5, ''), $6, $7, $8, $9)
		ON CONFLICT (idempotency_key) DO UPDATE SET
			status = EXCLUDED.status,
			head_sha = EXCLUDED.head_sha,
			report_json = EXCLUDED.report_json
		RETURNING id, created_at
	`,
		run.ID,
		run.IdempotencyKey,
		run.RepositoryID,
		run.WorkflowRunID,
		run.TaskID,
		run.Kind,
		string(run.Status),
		run.HeadSHA,
		reportRaw,
	).Scan(&run.ID, &run.CreatedAt)
	if err != nil {
		return domain.VerificationRun{}, fmt.Errorf("upserting verification run: %w", err)
	}
	return run, nil
}

func (p *PostgresStore) GetLatestVerificationRun(
	ctx context.Context,
	repositoryID string,
	kind string,
) (domain.VerificationRun, error) {
	var run domain.VerificationRun
	var statusStr string
	var reportRaw []byte
	var workflowRunID *string
	var taskID *string

	err := p.pool.QueryRow(ctx, `
		SELECT id, idempotency_key, repository_id, workflow_run_id, task_id,
			kind, status, head_sha, report_json, created_at
		FROM verification_runs
		WHERE repository_id = $1 AND ($2 = '' OR kind = $2)
		ORDER BY created_at DESC
		LIMIT 1
	`, repositoryID, kind).Scan(
		&run.ID,
		&run.IdempotencyKey,
		&run.RepositoryID,
		&workflowRunID,
		&taskID,
		&run.Kind,
		&statusStr,
		&run.HeadSHA,
		&reportRaw,
		&run.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.VerificationRun{}, ErrNotFound
	}
	if err != nil {
		return domain.VerificationRun{}, fmt.Errorf("fetching latest verification run: %w", err)
	}

	if workflowRunID != nil {
		run.WorkflowRunID = *workflowRunID
	}
	if taskID != nil {
		run.TaskID = *taskID
	}
	run.Status = contracts.VerificationStatus(statusStr)
	if err := json.Unmarshal(reportRaw, &run.Report); err != nil {
		return domain.VerificationRun{}, fmt.Errorf("decoding verification report: %w", err)
	}
	return run, nil
}

func (p *PostgresStore) CreateArtifact(ctx context.Context, artifact domain.Artifact) (domain.Artifact, error) {
	if artifact.ID == "" {
		artifact.ID = domain.NewID("art")
	}
	err := p.pool.QueryRow(ctx, `
		INSERT INTO artifacts (
			id, repository_id, workflow_run_id, kind, schema_version, content_type, storage_uri, content_json
		)
		VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), $4, $5, $6, $7, $8)
		RETURNING created_at
	`,
		artifact.ID,
		artifact.RepositoryID,
		artifact.WorkflowRunID,
		artifact.Kind,
		artifact.SchemaVersion,
		artifact.ContentType,
		artifact.StorageURI,
		nullableJSON(artifact.ContentJSON),
	).Scan(&artifact.CreatedAt)
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("creating artifact: %w", err)
	}
	return artifact, nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRepository(row rowScanner) (domain.Repository, error) {
	var repo domain.Repository
	var onboardingStatus string
	var baselineStatus string
	var profileRaw []byte
	var overrideRaw []byte

	err := row.Scan(
		&repo.ID,
		&repo.ProjectID,
		&repo.Owner,
		&repo.Name,
		&repo.FullName,
		&repo.CloneURL,
		&repo.DefaultBranch,
		&repo.MirrorPath,
		&onboardingStatus,
		&baselineStatus,
		&repo.MaxConcurrentTasks,
		&repo.DefaultMaxRepairs,
		&repo.DefaultAgentProvider,
		&repo.DefaultAgentModel,
		&repo.DefaultPlannerModel,
		&repo.DefaultReviewerModel,
		&profileRaw,
		&overrideRaw,
		&repo.LastOnboardedAt,
		&repo.CreatedAt,
		&repo.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Repository{}, ErrNotFound
	}
	if err != nil {
		return domain.Repository{}, fmt.Errorf("scanning repository: %w", err)
	}

	repo.OnboardingStatus = domain.OnboardingStatus(onboardingStatus)
	repo.BaselineStatus = domain.BaselineStatus(baselineStatus)

	if len(profileRaw) > 0 {
		var profile contracts.RepoProfile
		if err := json.Unmarshal(profileRaw, &profile); err != nil {
			return domain.Repository{}, fmt.Errorf("unmarshaling profile_json: %w", err)
		}
		repo.Profile = &profile
	}
	if len(overrideRaw) > 0 {
		var override domain.RepoOverrideConfig
		if err := json.Unmarshal(overrideRaw, &override); err != nil {
			return domain.Repository{}, fmt.Errorf("unmarshaling override_config_json: %w", err)
		}
		repo.OverrideConfig = &override
	}

	return repo, nil
}

func scanWorkflowRun(row rowScanner) (domain.WorkflowRun, error) {
	var run domain.WorkflowRun
	var statusStr string
	var repoID *string
	var taskID *string

	err := row.Scan(
		&run.ID,
		&run.Kind,
		&repoID,
		&taskID,
		&statusStr,
		&run.CurrentStep,
		&run.Priority,
		&run.InputJSON,
		&run.OutputJSON,
		&run.Attempt,
		&run.MaxAttempts,
		&run.NextRunAt,
		&run.LeaseOwner,
		&run.LeaseExpiresAt,
		&run.CancelRequested,
		&run.ErrorMessage,
		&run.StartedAt,
		&run.UpdatedAt,
		&run.CompletedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WorkflowRun{}, ErrNotFound
	}
	if err != nil {
		return domain.WorkflowRun{}, fmt.Errorf("scanning workflow run: %w", err)
	}

	run.Status = domain.WorkflowRunStatus(statusStr)
	if repoID != nil {
		run.RepositoryID = *repoID
	}
	if taskID != nil {
		run.TaskID = *taskID
	}
	return run, nil
}

func scanWorkflowStep(row rowScanner) (domain.WorkflowStep, error) {
	var step domain.WorkflowStep
	var statusStr string
	err := row.Scan(
		&step.ID,
		&step.WorkflowRunID,
		&step.StepName,
		&step.Attempt,
		&statusStr,
		&step.OutputJSON,
		&step.ErrorMessage,
		&step.StartedAt,
		&step.CompletedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.WorkflowStep{}, ErrNotFound
	}
	if err != nil {
		return domain.WorkflowStep{}, fmt.Errorf("scanning workflow step: %w", err)
	}
	step.Status = domain.WorkflowStepStatus(statusStr)
	return step, nil
}

func nullableJSON(raw []byte) any {
	if len(raw) == 0 {
		return nil
	}
	return raw
}
