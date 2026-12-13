package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (p *PostgresStore) GetPullRequestByNumber(
	ctx context.Context,
	repositoryID string,
	prNumber int,
) (domain.PullRequestRecord, error) {
	var pr domain.PullRequestRecord
	var wfID *string
	err := p.pool.QueryRow(ctx, `
		SELECT id, idempotency_key, repository_id, task_id, workflow_run_id,
			pr_number, url, head_branch, base_branch, head_sha, state, draft, created_at
		FROM pull_requests
		WHERE repository_id = $1 AND pr_number = $2
		ORDER BY created_at DESC
		LIMIT 1
	`, repositoryID, prNumber).Scan(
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
		return domain.PullRequestRecord{}, fmt.Errorf("fetching PR #%d for repo %s: %w", prNumber, repositoryID, err)
	}
	if wfID != nil {
		pr.WorkflowRunID = *wfID
	}
	return pr, nil
}

func (p *PostgresStore) AppendTaskLog(
	ctx context.Context,
	entry domain.TaskLogEvent,
) (domain.TaskLogEvent, error) {
	if entry.Stream == "" {
		entry.Stream = "workflow"
	}
	if entry.Level == "" {
		entry.Level = "info"
	}
	err := p.pool.QueryRow(ctx, `
		INSERT INTO task_log_events (task_id, workflow_run_id, stream, level, message)
		VALUES ($1, NULLIF($2, ''), $3, $4, $5)
		RETURNING id, created_at
	`,
		entry.TaskID,
		entry.WorkflowRunID,
		entry.Stream,
		entry.Level,
		entry.Message,
	).Scan(&entry.ID, &entry.CreatedAt)
	if err != nil {
		return domain.TaskLogEvent{}, fmt.Errorf("appending task log: %w", err)
	}
	return entry, nil
}

func (p *PostgresStore) ListTaskLogs(
	ctx context.Context,
	taskID string,
	afterID int64,
	limit int,
) ([]domain.TaskLogEvent, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, task_id, workflow_run_id, stream, level, message, created_at
		FROM task_log_events
		WHERE task_id = $1 AND id > $2
		ORDER BY id ASC
		LIMIT $3
	`, taskID, afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("listing task logs for %s: %w", taskID, err)
	}
	defer rows.Close()

	out := []domain.TaskLogEvent{}
	for rows.Next() {
		var item domain.TaskLogEvent
		var wfID *string
		if err := rows.Scan(
			&item.ID,
			&item.TaskID,
			&wfID,
			&item.Stream,
			&item.Level,
			&item.Message,
			&item.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning task log: %w", err)
		}
		if wfID != nil {
			item.WorkflowRunID = *wfID
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (p *PostgresStore) GetLatestArtifactByWorkflow(
	ctx context.Context,
	workflowRunID string,
	kind string,
) (domain.Artifact, error) {
	var art domain.Artifact
	var repoID, wfID, schemaVer, storageURI *string
	err := p.pool.QueryRow(ctx, `
		SELECT id, repository_id, workflow_run_id, kind, schema_version, content_type, storage_uri, content_json, created_at
		FROM artifacts
		WHERE workflow_run_id = $1 AND kind = $2
		ORDER BY created_at DESC
		LIMIT 1
	`, workflowRunID, kind).Scan(
		&art.ID,
		&repoID,
		&wfID,
		&art.Kind,
		&schemaVer,
		&art.ContentType,
		&storageURI,
		&art.ContentJSON,
		&art.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Artifact{}, ErrNotFound
	}
	if err != nil {
		return domain.Artifact{}, fmt.Errorf("fetching latest %s artifact for workflow %s: %w", kind, workflowRunID, err)
	}
	if repoID != nil {
		art.RepositoryID = *repoID
	}
	if wfID != nil {
		art.WorkflowRunID = *wfID
	}
	if schemaVer != nil {
		art.SchemaVersion = *schemaVer
	}
	if storageURI != nil {
		art.StorageURI = *storageURI
	}
	return art, nil
}
