-- Stage 6: Per-repository concurrency policies, workflow prioritization, and metrics indexes

ALTER TABLE repositories
    ADD COLUMN IF NOT EXISTS max_concurrent_tasks INTEGER NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS default_max_repairs INTEGER NOT NULL DEFAULT 2;

ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS priority INTEGER NOT NULL DEFAULT 0;

ALTER TABLE workflow_runs
    ADD COLUMN IF NOT EXISTS priority INTEGER NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_workflow_runs_repo_status
    ON workflow_runs(repository_id, status)
    WHERE repository_id IS NOT NULL;
