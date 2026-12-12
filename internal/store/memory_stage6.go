package store

import (
	"context"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (m *MemoryStore) UpdateRepositoryPolicy(
	_ context.Context,
	repoID string,
	policy domain.RepoPolicy,
) (domain.Repository, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	repo, ok := m.repos[repoID]
	if !ok {
		return domain.Repository{}, ErrNotFound
	}
	if policy.MaxConcurrentTasks > 0 {
		repo.MaxConcurrentTasks = policy.MaxConcurrentTasks
	}
	if policy.DefaultMaxRepairs >= 0 {
		repo.DefaultMaxRepairs = policy.DefaultMaxRepairs
	}
	repo.DefaultAgentProvider = policy.DefaultAgentProvider
	repo.DefaultAgentModel = policy.DefaultAgentModel
	repo.DefaultPlannerModel = policy.DefaultPlannerModel
	repo.DefaultReviewerModel = policy.DefaultReviewerModel
	repo.UpdatedAt = time.Now().UTC()
	m.repos[repoID] = repo
	return repo, nil
}

func (m *MemoryStore) ListExpiredWorkspaces(
	_ context.Context,
	readyCutoff time.Time,
	failedCutoff time.Time,
) ([]domain.Workspace, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := []domain.Workspace{}
	for _, ws := range m.workspaces {
		switch ws.Status {
		case domain.WorkspaceFailed:
			if ws.CreatedAt.Before(failedCutoff) {
				out = append(out, ws)
			}
		case domain.WorkspaceReady:
			if ws.CreatedAt.Before(readyCutoff) {
				out = append(out, ws)
			}
		}
	}
	return out, nil
}

func (m *MemoryStore) ComputeMetrics(_ context.Context) (domain.FactoryMetrics, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var metrics domain.FactoryMetrics
	metrics.TotalRepositories = len(m.repos)
	metrics.TotalTasks = len(m.tasks)

	totalRepairs := 0
	var totalTimeToPRSec float64
	prByTask := map[string]domain.PullRequestRecord{}
	for _, pr := range m.pullRequests {
		prByTask[pr.TaskID] = pr
	}

	firstPassTasks := 0
	for _, task := range m.tasks {
		totalRepairs += task.RepairAttempts
		switch task.Status {
		case domain.TaskPRCreated:
			metrics.PRCreatedCount++
			if task.RepairAttempts == 0 {
				firstPassTasks++
			}
			if pr, ok := prByTask[task.ID]; ok {
				dur := pr.CreatedAt.Sub(task.CreatedAt).Seconds()
				if dur >= 0 {
					totalTimeToPRSec += dur
				}
			}
		case domain.TaskNeedsHuman:
			metrics.NeedsHumanCount++
		case domain.TaskFailed:
			metrics.FailedCount++
		case domain.TaskRejected:
			metrics.RejectedCount++
		}
	}

	passedVerifications := 0
	for _, vr := range m.verificationRuns {
		metrics.VerificationRunsTotal++
		if vr.Status == contracts.VerificationStatusPassed {
			passedVerifications++
		}
	}

	for _, ar := range m.agentRuns {
		metrics.TotalEstimatedCostUSD += ar.EstimatedCostUSD
	}

	if metrics.TotalTasks > 0 {
		metrics.IssueToPRCompletionRate = float64(metrics.PRCreatedCount) / float64(metrics.TotalTasks)
		metrics.AvgRepairAttemptsPerTask = float64(totalRepairs) / float64(metrics.TotalTasks)
	}
	if metrics.VerificationRunsTotal > 0 {
		metrics.VerificationPassRate = float64(passedVerifications) / float64(metrics.VerificationRunsTotal)
	}
	if metrics.PRCreatedCount > 0 {
		metrics.FirstPassVerificationRate = float64(firstPassTasks) / float64(metrics.PRCreatedCount)
		metrics.AvgCostPerSuccessfulTaskUSD = metrics.TotalEstimatedCostUSD / float64(metrics.PRCreatedCount)
		metrics.AvgTimeToPRSeconds = totalTimeToPRSec / float64(metrics.PRCreatedCount)
	}

	return metrics, nil
}
