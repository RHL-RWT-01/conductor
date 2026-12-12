package store

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (m *MemoryStore) UpsertIssue(_ context.Context, issue domain.Issue) (domain.Issue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	if issue.ExternalNumber != nil {
		for id, existing := range m.issues {
			if existing.RepositoryID == issue.RepositoryID &&
				existing.ExternalNumber != nil &&
				*existing.ExternalNumber == *issue.ExternalNumber {
				existing.Title = issue.Title
				existing.Body = issue.Body
				existing.URL = issue.URL
				existing.State = issue.State
				existing.UpdatedAt = now
				m.issues[id] = existing
				return existing, nil
			}
		}
	}

	if issue.ID == "" {
		issue.ID = domain.NewID("iss")
	}
	if issue.State == "" {
		issue.State = "open"
	}
	if issue.Source == "" {
		issue.Source = "manual"
	}
	issue.CreatedAt = now
	issue.UpdatedAt = now
	m.issues[issue.ID] = issue
	return issue, nil
}

func (m *MemoryStore) GetIssue(_ context.Context, id string) (domain.Issue, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	issue, ok := m.issues[id]
	if !ok {
		return domain.Issue{}, ErrNotFound
	}
	return issue, nil
}

func (m *MemoryStore) CreateTask(_ context.Context, task domain.Task) (domain.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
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
	task.CreatedAt = now
	task.UpdatedAt = now
	m.tasks[task.ID] = task
	return task, nil
}

func (m *MemoryStore) GetTask(_ context.Context, id string) (domain.Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	task, ok := m.tasks[id]
	if !ok {
		return domain.Task{}, ErrNotFound
	}
	return task, nil
}

func (m *MemoryStore) ListTasks(_ context.Context, filter TaskFilter) ([]domain.Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := []domain.Task{}
	for _, t := range m.tasks {
		if filter.RepositoryID != "" && t.RepositoryID != filter.RepositoryID {
			continue
		}
		if filter.Status != "" && t.Status != filter.Status {
			continue
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b domain.Task) int {
		if a.CreatedAt.After(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	if filter.Limit > 0 && len(out) > filter.Limit {
		out = out[:filter.Limit]
	}
	return out, nil
}

func (m *MemoryStore) AttachTaskWorkflowRun(_ context.Context, taskID, workflowRunID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	task, ok := m.tasks[taskID]
	if !ok {
		return ErrNotFound
	}
	task.WorkflowRunID = workflowRunID
	task.UpdatedAt = time.Now().UTC()
	m.tasks[taskID] = task
	return nil
}

func (m *MemoryStore) UpdateTaskStatus(_ context.Context, taskID string, next domain.TaskStatus) (domain.Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	task, ok := m.tasks[taskID]
	if !ok {
		return domain.Task{}, ErrNotFound
	}
	if task.Status == next {
		return task, nil
	}
	if !domain.CanTransitionTask(task.Status, next) {
		return domain.Task{}, fmt.Errorf("%w: %s -> %s", ErrInvalidTransition, task.Status, next)
	}
	task.Status = next
	task.UpdatedAt = time.Now().UTC()
	m.tasks[taskID] = task
	return task, nil
}

func (m *MemoryStore) CreateImplementationPlan(
	_ context.Context,
	plan domain.ImplementationPlanRecord,
) (domain.ImplementationPlanRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if plan.ID == "" {
		plan.ID = domain.NewID("plan")
	}
	if plan.Status == "" {
		plan.Status = domain.PlanPendingApproval
	}
	if plan.Version <= 0 {
		maxVer := 0
		for _, existing := range m.plans {
			if existing.TaskID == plan.TaskID && existing.Version > maxVer {
				maxVer = existing.Version
			}
		}
		plan.Version = maxVer + 1
	}
	plan.CreatedAt = time.Now().UTC()
	m.plans[plan.ID] = plan
	return plan, nil
}

func (m *MemoryStore) GetLatestImplementationPlan(
	_ context.Context,
	taskID string,
) (domain.ImplementationPlanRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var latest domain.ImplementationPlanRecord
	found := false
	for _, p := range m.plans {
		if p.TaskID != taskID {
			continue
		}
		if !found || p.Version > latest.Version {
			latest = p
			found = true
		}
	}
	if !found {
		return domain.ImplementationPlanRecord{}, ErrNotFound
	}
	return latest, nil
}

func (m *MemoryStore) UpdateImplementationPlanDecision(
	_ context.Context,
	planID string,
	status domain.PlanStatus,
	reviewer string,
	comment string,
) (domain.ImplementationPlanRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	plan, ok := m.plans[planID]
	if !ok {
		return domain.ImplementationPlanRecord{}, ErrNotFound
	}
	now := time.Now().UTC()
	plan.Status = status
	plan.ReviewedBy = reviewer
	plan.ReviewComment = comment
	plan.ReviewedAt = &now
	m.plans[planID] = plan
	return plan, nil
}
