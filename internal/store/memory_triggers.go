package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (m *MemoryStore) GetSpendSince(_ context.Context, since time.Time) (float64, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var total float64
	for _, r := range m.agentRuns {
		if !r.CreatedAt.Before(since) {
			total += r.EstimatedCostUSD
		}
	}
	return total, nil
}

func (m *MemoryStore) CreateTriggerRule(_ context.Context, rule domain.TriggerRule) (domain.TriggerRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	if rule.ID == "" {
		rule.ID = domain.NewID("trg")
	}
	if rule.AutonomyMode == "" {
		rule.AutonomyMode = domain.AutonomyRequirePlanApproval
	}
	if rule.CooldownSeconds < 0 {
		rule.CooldownSeconds = 0
	}
	if rule.MaxRecursionDepth <= 0 {
		rule.MaxRecursionDepth = 2
	}
	rule.CreatedAt = now
	rule.UpdatedAt = now
	m.triggerRules[rule.ID] = rule
	return rule, nil
}

func (m *MemoryStore) GetTriggerRule(_ context.Context, id string) (domain.TriggerRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	rule, ok := m.triggerRules[id]
	if !ok {
		return domain.TriggerRule{}, ErrNotFound
	}
	return rule, nil
}

func (m *MemoryStore) ListTriggerRules(_ context.Context, repositoryID string) ([]domain.TriggerRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := []domain.TriggerRule{}
	for _, r := range m.triggerRules {
		if repositoryID != "" && r.RepositoryID != repositoryID {
			continue
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b domain.TriggerRule) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (m *MemoryStore) ListEnabledTriggerRulesBySource(
	_ context.Context,
	source domain.TriggerSource,
) ([]domain.TriggerRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := []domain.TriggerRule{}
	for _, r := range m.triggerRules {
		if r.Enabled && r.Source == source {
			out = append(out, r)
		}
	}
	return out, nil
}

func (m *MemoryStore) UpdateTriggerRule(_ context.Context, rule domain.TriggerRule) (domain.TriggerRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, ok := m.triggerRules[rule.ID]
	if !ok {
		return domain.TriggerRule{}, ErrNotFound
	}
	if rule.Name != "" {
		existing.Name = rule.Name
	}
	existing.Enabled = rule.Enabled
	if rule.AutonomyMode != "" {
		existing.AutonomyMode = rule.AutonomyMode
	}
	existing.Filter = rule.Filter
	if rule.CooldownSeconds >= 0 {
		existing.CooldownSeconds = rule.CooldownSeconds
	}
	if rule.MaxRecursionDepth > 0 {
		existing.MaxRecursionDepth = rule.MaxRecursionDepth
	}
	existing.Priority = rule.Priority
	existing.UpdatedAt = time.Now().UTC()
	m.triggerRules[rule.ID] = existing
	return existing, nil
}

func (m *MemoryStore) MarkTriggerRuleTriggered(_ context.Context, id string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	rule, ok := m.triggerRules[id]
	if !ok {
		return ErrNotFound
	}
	rule.LastTriggeredAt = &at
	rule.UpdatedAt = time.Now().UTC()
	m.triggerRules[id] = rule
	return nil
}

func (m *MemoryStore) DeleteTriggerRule(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.triggerRules[id]; !ok {
		return ErrNotFound
	}
	delete(m.triggerRules, id)
	return nil
}

func (m *MemoryStore) RecordTriggerEvent(_ context.Context, ev domain.TriggerEvent) (domain.TriggerEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if ev.ID == "" {
		ev.ID = domain.NewID("tevt")
	}
	if ev.CreatedAt.IsZero() {
		ev.CreatedAt = time.Now().UTC()
	}
	m.triggerEvents = append(m.triggerEvents, ev)
	return ev, nil
}

func (m *MemoryStore) HasRecentAcceptedTriggerEvent(
	_ context.Context,
	ruleID string,
	dedupeKey string,
	since time.Time,
) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if dedupeKey == "" {
		return false, nil
	}
	for _, ev := range m.triggerEvents {
		if ev.TriggerRuleID == ruleID &&
			ev.DedupeKey == dedupeKey &&
			ev.Status == domain.TriggerEventAccepted &&
			!ev.CreatedAt.Before(since) {
			return true, nil
		}
	}
	return false, nil
}

func (m *MemoryStore) ListTriggerEvents(_ context.Context, limit int) ([]domain.TriggerEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if limit <= 0 {
		limit = 50
	}
	out := slices.Clone(m.triggerEvents)
	slices.SortFunc(out, func(a, b domain.TriggerEvent) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
