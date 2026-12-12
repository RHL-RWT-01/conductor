package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (m *MemoryStore) UpdateTaskBranch(_ context.Context, taskID, branchName string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	task, ok := m.tasks[taskID]
	if !ok {
		return ErrNotFound
	}
	task.BranchName = branchName
	task.UpdatedAt = time.Now().UTC()
	m.tasks[taskID] = task
	return nil
}

func (m *MemoryStore) IncrementTaskRepairAttempts(_ context.Context, taskID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	task, ok := m.tasks[taskID]
	if !ok {
		return 0, ErrNotFound
	}
	task.RepairAttempts++
	task.UpdatedAt = time.Now().UTC()
	m.tasks[taskID] = task
	return task.RepairAttempts, nil
}

func (m *MemoryStore) UpsertAgentRun(_ context.Context, run domain.AgentRun) (domain.AgentRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existingID, ok := m.agentRunByIK[run.IdempotencyKey]; ok {
		existing := m.agentRuns[existingID]
		run.ID = existing.ID
		run.CreatedAt = existing.CreatedAt
		m.agentRuns[existingID] = run
		return run, nil
	}
	if run.ID == "" {
		run.ID = domain.NewID("arun")
	}
	if run.ChangedFiles == nil {
		run.ChangedFiles = []string{}
	}
	if run.Commits == nil {
		run.Commits = []string{}
	}
	run.CreatedAt = time.Now().UTC()
	m.agentRuns[run.ID] = run
	m.agentRunByIK[run.IdempotencyKey] = run.ID
	return run, nil
}

func (m *MemoryStore) ListAgentRunsByTask(_ context.Context, taskID string) ([]domain.AgentRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := []domain.AgentRun{}
	for _, r := range m.agentRuns {
		if r.TaskID == taskID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b domain.AgentRun) int {
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (m *MemoryStore) ListVerificationRunsByTask(_ context.Context, taskID string) ([]domain.VerificationRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := []domain.VerificationRun{}
	for _, r := range m.verificationRuns {
		if r.TaskID == taskID {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b domain.VerificationRun) int {
		if a.CreatedAt.Before(b.CreatedAt) {
			return -1
		}
		if a.CreatedAt.After(b.CreatedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func (m *MemoryStore) UpsertReview(_ context.Context, rev domain.ReviewRecord) (domain.ReviewRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existingID, ok := m.reviewByIK[rev.IdempotencyKey]; ok {
		existing := m.reviews[existingID]
		rev.ID = existing.ID
		rev.CreatedAt = existing.CreatedAt
		m.reviews[existingID] = rev
		return rev, nil
	}
	if rev.ID == "" {
		rev.ID = domain.NewID("rev")
	}
	rev.CreatedAt = time.Now().UTC()
	m.reviews[rev.ID] = rev
	m.reviewByIK[rev.IdempotencyKey] = rev.ID
	return rev, nil
}

func (m *MemoryStore) GetLatestReviewByTask(_ context.Context, taskID string) (domain.ReviewRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var latest domain.ReviewRecord
	found := false
	for _, rev := range m.reviews {
		if rev.TaskID != taskID {
			continue
		}
		if !found || rev.CreatedAt.After(latest.CreatedAt) {
			latest = rev
			found = true
		}
	}
	if !found {
		return domain.ReviewRecord{}, ErrNotFound
	}
	return latest, nil
}

func (m *MemoryStore) UpsertPullRequest(_ context.Context, pr domain.PullRequestRecord) (domain.PullRequestRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existingID, ok := m.pullRequestByIK[pr.IdempotencyKey]; ok {
		existing := m.pullRequests[existingID]
		pr.ID = existing.ID
		pr.CreatedAt = existing.CreatedAt
		m.pullRequests[existingID] = pr
		return pr, nil
	}
	if pr.ID == "" {
		pr.ID = domain.NewID("pr")
	}
	pr.CreatedAt = time.Now().UTC()
	m.pullRequests[pr.ID] = pr
	m.pullRequestByIK[pr.IdempotencyKey] = pr.ID
	return pr, nil
}

func (m *MemoryStore) GetPullRequestByTask(_ context.Context, taskID string) (domain.PullRequestRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var latest domain.PullRequestRecord
	found := false
	for _, pr := range m.pullRequests {
		if pr.TaskID != taskID {
			continue
		}
		if !found || pr.CreatedAt.After(latest.CreatedAt) {
			latest = pr
			found = true
		}
	}
	if !found {
		return domain.PullRequestRecord{}, ErrNotFound
	}
	return latest, nil
}
