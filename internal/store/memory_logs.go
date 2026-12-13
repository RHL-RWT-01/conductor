package store

import (
	"context"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

func (m *MemoryStore) GetPullRequestByNumber(
	_ context.Context,
	repositoryID string,
	prNumber int,
) (domain.PullRequestRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var latest domain.PullRequestRecord
	found := false
	for _, pr := range m.pullRequests {
		if pr.RepositoryID != repositoryID || pr.PRNumber != prNumber {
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

func (m *MemoryStore) AppendTaskLog(
	_ context.Context,
	entry domain.TaskLogEvent,
) (domain.TaskLogEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.nextLogSeq++
	entry.ID = m.nextLogSeq
	if entry.Stream == "" {
		entry.Stream = "workflow"
	}
	if entry.Level == "" {
		entry.Level = "info"
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	m.taskLogs[entry.TaskID] = append(m.taskLogs[entry.TaskID], entry)
	return entry, nil
}

func (m *MemoryStore) ListTaskLogs(
	_ context.Context,
	taskID string,
	afterID int64,
	limit int,
) ([]domain.TaskLogEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if limit <= 0 {
		limit = 500
	}
	src := m.taskLogs[taskID]
	out := make([]domain.TaskLogEvent, 0, len(src))
	for _, item := range src {
		if item.ID <= afterID {
			continue
		}
		out = append(out, item)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (m *MemoryStore) GetLatestArtifactByWorkflow(
	_ context.Context,
	workflowRunID string,
	kind string,
) (domain.Artifact, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var latest domain.Artifact
	found := false
	for _, art := range m.artifacts {
		if art.WorkflowRunID != workflowRunID || art.Kind != kind {
			continue
		}
		if !found || !art.CreatedAt.Before(latest.CreatedAt) {
			latest = art
			found = true
		}
	}
	if !found {
		return domain.Artifact{}, ErrNotFound
	}
	return latest, nil
}
