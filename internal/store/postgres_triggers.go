package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (p *PostgresStore) GetSpendSince(ctx context.Context, since time.Time) (float64, error) {
	var total float64
	err := p.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(estimated_cost_usd), 0)
		FROM agent_runs
		WHERE created_at >= $1
	`, since).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("querying spend since %s: %w", since.Format(time.RFC3339), err)
	}
	return total, nil
}

func (p *PostgresStore) CreateTriggerRule(ctx context.Context, rule domain.TriggerRule) (domain.TriggerRule, error) {
	if rule.ID == "" {
		rule.ID = domain.NewID("trg")
	}
	if rule.AutonomyMode == "" {
		rule.AutonomyMode = domain.AutonomyRequirePlanApproval
	}
	if rule.MaxRecursionDepth <= 0 {
		rule.MaxRecursionDepth = 2
	}

	filterRaw, err := json.Marshal(rule.Filter)
	if err != nil {
		return domain.TriggerRule{}, fmt.Errorf("marshaling trigger filter: %w", err)
	}

	row := p.pool.QueryRow(ctx, `
		INSERT INTO trigger_rules (
			id, repository_id, name, source, enabled, webhook_secret,
			autonomy_mode, filter_json, cooldown_seconds, max_recursion_depth, priority
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		RETURNING id, repository_id, name, source, enabled, webhook_secret,
			autonomy_mode, filter_json, cooldown_seconds, max_recursion_depth, priority,
			last_triggered_at, created_at, updated_at
	`,
		rule.ID,
		rule.RepositoryID,
		rule.Name,
		string(rule.Source),
		rule.Enabled,
		rule.WebhookSecret,
		string(rule.AutonomyMode),
		filterRaw,
		rule.CooldownSeconds,
		rule.MaxRecursionDepth,
		rule.Priority,
	)
	return scanTriggerRule(row)
}

func (p *PostgresStore) GetTriggerRule(ctx context.Context, id string) (domain.TriggerRule, error) {
	row := p.pool.QueryRow(ctx, `
		SELECT id, repository_id, name, source, enabled, webhook_secret,
			autonomy_mode, filter_json, cooldown_seconds, max_recursion_depth, priority,
			last_triggered_at, created_at, updated_at
		FROM trigger_rules
		WHERE id = $1
	`, id)
	return scanTriggerRule(row)
}

func (p *PostgresStore) ListTriggerRules(ctx context.Context, repositoryID string) ([]domain.TriggerRule, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, repository_id, name, source, enabled, webhook_secret,
			autonomy_mode, filter_json, cooldown_seconds, max_recursion_depth, priority,
			last_triggered_at, created_at, updated_at
		FROM trigger_rules
		WHERE ($1 = '' OR repository_id = $1)
		ORDER BY created_at DESC
	`, repositoryID)
	if err != nil {
		return nil, fmt.Errorf("listing trigger rules: %w", err)
	}
	defer rows.Close()

	rules := []domain.TriggerRule{}
	for rows.Next() {
		r, err := scanTriggerRule(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, r)
	}
	return rules, rows.Err()
}

func (p *PostgresStore) ListEnabledTriggerRulesBySource(
	ctx context.Context,
	source domain.TriggerSource,
) ([]domain.TriggerRule, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, repository_id, name, source, enabled, webhook_secret,
			autonomy_mode, filter_json, cooldown_seconds, max_recursion_depth, priority,
			last_triggered_at, created_at, updated_at
		FROM trigger_rules
		WHERE enabled = TRUE AND source = $1
		ORDER BY priority DESC, created_at ASC
	`, string(source))
	if err != nil {
		return nil, fmt.Errorf("listing enabled trigger rules for %s: %w", source, err)
	}
	defer rows.Close()

	rules := []domain.TriggerRule{}
	for rows.Next() {
		r, err := scanTriggerRule(rows)
		if err != nil {
			return nil, err
		}
		rules = append(rules, r)
	}
	return rules, rows.Err()
}

func (p *PostgresStore) UpdateTriggerRule(ctx context.Context, rule domain.TriggerRule) (domain.TriggerRule, error) {
	filterRaw, err := json.Marshal(rule.Filter)
	if err != nil {
		return domain.TriggerRule{}, fmt.Errorf("marshaling trigger filter: %w", err)
	}
	row := p.pool.QueryRow(ctx, `
		UPDATE trigger_rules
		SET
			name = CASE WHEN $2 <> '' THEN $2 ELSE name END,
			enabled = $3,
			autonomy_mode = CASE WHEN $4 <> '' THEN $4 ELSE autonomy_mode END,
			filter_json = $5,
			cooldown_seconds = $6,
			max_recursion_depth = CASE WHEN $7 > 0 THEN $7 ELSE max_recursion_depth END,
			priority = $8,
			updated_at = NOW()
		WHERE id = $1
		RETURNING id, repository_id, name, source, enabled, webhook_secret,
			autonomy_mode, filter_json, cooldown_seconds, max_recursion_depth, priority,
			last_triggered_at, created_at, updated_at
	`,
		rule.ID,
		rule.Name,
		rule.Enabled,
		string(rule.AutonomyMode),
		filterRaw,
		rule.CooldownSeconds,
		rule.MaxRecursionDepth,
		rule.Priority,
	)
	return scanTriggerRule(row)
}

func (p *PostgresStore) MarkTriggerRuleTriggered(ctx context.Context, id string, at time.Time) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE trigger_rules SET last_triggered_at = $2, updated_at = NOW() WHERE id = $1
	`, id, at)
	if err != nil {
		return fmt.Errorf("marking trigger rule %s triggered: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) DeleteTriggerRule(ctx context.Context, id string) error {
	tag, err := p.pool.Exec(ctx, `DELETE FROM trigger_rules WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("deleting trigger rule %s: %w", id, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (p *PostgresStore) RecordTriggerEvent(ctx context.Context, ev domain.TriggerEvent) (domain.TriggerEvent, error) {
	if ev.ID == "" {
		ev.ID = domain.NewID("tevt")
	}
	err := p.pool.QueryRow(ctx, `
		INSERT INTO trigger_events (
			id, trigger_rule_id, repository_id, source, event_type,
			dedupe_key, status, task_id, reason, payload_json
		)
		VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), $4, $5, $6, $7, NULLIF($8, ''), $9, $10)
		RETURNING created_at
	`,
		ev.ID,
		ev.TriggerRuleID,
		ev.RepositoryID,
		string(ev.Source),
		ev.EventType,
		ev.DedupeKey,
		string(ev.Status),
		ev.TaskID,
		ev.Reason,
		nullableJSON(ev.PayloadJSON),
	).Scan(&ev.CreatedAt)
	if err != nil {
		return domain.TriggerEvent{}, fmt.Errorf("recording trigger event: %w", err)
	}
	return ev, nil
}

func (p *PostgresStore) HasRecentAcceptedTriggerEvent(
	ctx context.Context,
	ruleID string,
	dedupeKey string,
	since time.Time,
) (bool, error) {
	if dedupeKey == "" {
		return false, nil
	}
	var exists bool
	err := p.pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM trigger_events
			WHERE trigger_rule_id = $1
			  AND dedupe_key = $2
			  AND status = 'accepted'
			  AND created_at >= $3
		)
	`, ruleID, dedupeKey, since).Scan(&exists)
	if err != nil {
		return false, fmt.Errorf("checking trigger dedupe: %w", err)
	}
	return exists, nil
}

func (p *PostgresStore) ListTriggerEvents(ctx context.Context, limit int) ([]domain.TriggerEvent, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, trigger_rule_id, repository_id, source, event_type,
			dedupe_key, status, task_id, reason, payload_json, created_at
		FROM trigger_events
		ORDER BY created_at DESC
		LIMIT $1
	`, limit)
	if err != nil {
		return nil, fmt.Errorf("listing trigger events: %w", err)
	}
	defer rows.Close()

	events := []domain.TriggerEvent{}
	for rows.Next() {
		var ev domain.TriggerEvent
		var ruleID *string
		var repoID *string
		var taskID *string
		var sourceStr string
		var statusStr string
		if err := rows.Scan(
			&ev.ID,
			&ruleID,
			&repoID,
			&sourceStr,
			&ev.EventType,
			&ev.DedupeKey,
			&statusStr,
			&taskID,
			&ev.Reason,
			&ev.PayloadJSON,
			&ev.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning trigger event: %w", err)
		}
		if ruleID != nil {
			ev.TriggerRuleID = *ruleID
		}
		if repoID != nil {
			ev.RepositoryID = *repoID
		}
		if taskID != nil {
			ev.TaskID = *taskID
		}
		ev.Source = domain.TriggerSource(sourceStr)
		ev.Status = domain.TriggerEventStatus(statusStr)
		events = append(events, ev)
	}
	return events, rows.Err()
}

func scanTriggerRule(row rowScanner) (domain.TriggerRule, error) {
	var r domain.TriggerRule
	var sourceStr string
	var autonomyStr string
	var filterRaw []byte

	err := row.Scan(
		&r.ID,
		&r.RepositoryID,
		&r.Name,
		&sourceStr,
		&r.Enabled,
		&r.WebhookSecret,
		&autonomyStr,
		&filterRaw,
		&r.CooldownSeconds,
		&r.MaxRecursionDepth,
		&r.Priority,
		&r.LastTriggeredAt,
		&r.CreatedAt,
		&r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.TriggerRule{}, ErrNotFound
	}
	if err != nil {
		return domain.TriggerRule{}, fmt.Errorf("scanning trigger rule: %w", err)
	}
	r.Source = domain.TriggerSource(sourceStr)
	r.AutonomyMode = domain.AutonomyMode(autonomyStr)
	if len(filterRaw) > 0 {
		_ = json.Unmarshal(filterRaw, &r.Filter)
	}
	return r, nil
}
