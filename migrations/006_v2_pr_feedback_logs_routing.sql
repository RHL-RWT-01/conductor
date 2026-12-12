-- v2: PR review-comment feedback loops, per-repo/per-task model routing, and durable live execution logs

ALTER TABLE repositories
    ADD COLUMN IF NOT EXISTS default_agent_provider TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS default_agent_model    TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS default_planner_model  TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS default_reviewer_model TEXT NOT NULL DEFAULT '';

ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS parent_task_id  TEXT REFERENCES tasks(id) ON DELETE SET NULL,
    ADD COLUMN IF NOT EXISTS pr_number       INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS agent_provider  TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS agent_model     TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS planner_model   TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS reviewer_model  TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_pull_requests_repo_number
    ON pull_requests (repository_id, pr_number)
    WHERE pr_number > 0;

CREATE TABLE IF NOT EXISTS task_log_events (
    id              BIGSERIAL PRIMARY KEY,
    task_id         TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    workflow_run_id TEXT REFERENCES workflow_runs(id) ON DELETE SET NULL,
    stream          TEXT NOT NULL DEFAULT 'workflow', -- workflow | agent | verify | review
    level           TEXT NOT NULL DEFAULT 'info',     -- info | warn | error | stdout | stderr
    message         TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_task_log_events_task_seq
    ON task_log_events (task_id, id ASC);
