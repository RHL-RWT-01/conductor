-- Phase A: Configurable trigger rules, webhook event audit/dedupe ledger, and autonomy guardrails

ALTER TABLE tasks
    ADD COLUMN IF NOT EXISTS autonomy_mode TEXT NOT NULL DEFAULT 'require_plan_approval',
    ADD COLUMN IF NOT EXISTS origin_trigger_id TEXT,
    ADD COLUMN IF NOT EXISTS recursion_depth INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS trigger_rules (
    id TEXT PRIMARY KEY,
    repository_id TEXT NOT NULL REFERENCES repositories(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    source TEXT NOT NULL, -- 'github' | 'sentry' | 'custom' | 'schedule'
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    webhook_secret TEXT NOT NULL DEFAULT '',
    autonomy_mode TEXT NOT NULL DEFAULT 'require_plan_approval', -- 'require_plan_approval' | 'auto_draft_pr'
    filter_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    cooldown_seconds INTEGER NOT NULL DEFAULT 3600,
    max_recursion_depth INTEGER NOT NULL DEFAULT 2,
    priority INTEGER NOT NULL DEFAULT 0,
    last_triggered_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_trigger_rules_repo_source
    ON trigger_rules(repository_id, source)
    WHERE enabled = TRUE;

CREATE TABLE IF NOT EXISTS trigger_events (
    id TEXT PRIMARY KEY,
    trigger_rule_id TEXT REFERENCES trigger_rules(id) ON DELETE SET NULL,
    repository_id TEXT REFERENCES repositories(id) ON DELETE CASCADE,
    source TEXT NOT NULL,
    event_type TEXT NOT NULL,
    dedupe_key TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL, -- 'accepted' | 'deduplicated' | 'ignored' | 'blocked_budget' | 'blocked_recursion' | 'error'
    task_id TEXT REFERENCES tasks(id) ON DELETE SET NULL,
    reason TEXT NOT NULL DEFAULT '',
    payload_json JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_trigger_events_dedupe
    ON trigger_events(trigger_rule_id, dedupe_key, created_at DESC)
    WHERE status = 'accepted';

CREATE INDEX IF NOT EXISTS idx_trigger_events_created_at
    ON trigger_events(created_at DESC);
