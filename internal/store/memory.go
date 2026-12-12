package store

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

var _ Store = (*MemoryStore)(nil)

// MemoryStore is an in-memory Store implementation for unit tests and local dry runs.
type MemoryStore struct {
	mu               sync.RWMutex
	projects         map[string]domain.Project
	repos            map[string]domain.Repository
	workflowRuns     map[string]domain.WorkflowRun
	workflowSteps    map[string]map[string]domain.WorkflowStep // runID -> stepName -> step
	workflowSignals  map[string][]domain.WorkflowSignal        // runID -> signals
	workspaces       map[string]domain.Workspace
	verificationRuns map[string]domain.VerificationRun
	verificationByIK map[string]string
	artifacts        map[string]domain.Artifact
	issues           map[string]domain.Issue
	tasks            map[string]domain.Task
	plans            map[string]domain.ImplementationPlanRecord
	agentRuns        map[string]domain.AgentRun
	agentRunByIK     map[string]string
	reviews          map[string]domain.ReviewRecord
	reviewByIK       map[string]string
	pullRequests     map[string]domain.PullRequestRecord
	pullRequestByIK  map[string]string
	triggerRules     map[string]domain.TriggerRule
	triggerEvents    []domain.TriggerEvent
	taskLogs         map[string][]domain.TaskLogEvent
	nextLogSeq       int64
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		projects:         map[string]domain.Project{},
		repos:            map[string]domain.Repository{},
		workflowRuns:     map[string]domain.WorkflowRun{},
		workflowSteps:    map[string]map[string]domain.WorkflowStep{},
		workflowSignals:  map[string][]domain.WorkflowSignal{},
		workspaces:       map[string]domain.Workspace{},
		verificationRuns: map[string]domain.VerificationRun{},
		verificationByIK: map[string]string{},
		artifacts:        map[string]domain.Artifact{},
		issues:           map[string]domain.Issue{},
		tasks:            map[string]domain.Task{},
		plans:            map[string]domain.ImplementationPlanRecord{},
		agentRuns:        map[string]domain.AgentRun{},
		agentRunByIK:     map[string]string{},
		reviews:          map[string]domain.ReviewRecord{},
		reviewByIK:       map[string]string{},
		pullRequests:     map[string]domain.PullRequestRecord{},
		pullRequestByIK:  map[string]string{},
		triggerRules:     map[string]domain.TriggerRule{},
		triggerEvents:    []domain.TriggerEvent{},
		taskLogs:         map[string][]domain.TaskLogEvent{},
	}
}

func (m *MemoryStore) EnsureDefaultProject(_ context.Context) (domain.Project, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, p := range m.projects {
		if p.Name == "default" {
			return p, nil
		}
	}

	now := time.Now().UTC()
	p := domain.Project{
		ID:          domain.NewID("proj"),
		Name:        "default",
		Description: "Default local Engineering Factory project",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	m.projects[p.ID] = p
	return p, nil
}

func (m *MemoryStore) UpsertRepository(_ context.Context, repo domain.Repository) (domain.Repository, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	for id, existing := range m.repos {
		if strings.EqualFold(existing.FullName, repo.FullName) {
			existing.CloneURL = repo.CloneURL
			existing.DefaultBranch = repo.DefaultBranch
			if repo.OnboardingStatus != "" {
				existing.OnboardingStatus = repo.OnboardingStatus
			}
			if repo.OverrideConfig != nil {
				existing.OverrideConfig = repo.OverrideConfig
			}
			existing.UpdatedAt = now
			m.repos[id] = existing
			return existing, nil
		}
	}

	if repo.ID == "" {
		repo.ID = domain.NewID("repo")
	}
	if repo.OnboardingStatus == "" {
		repo.OnboardingStatus = domain.OnboardingPending
	}
	if repo.BaselineStatus == "" {
		repo.BaselineStatus = domain.BaselineNotRun
	}
	if repo.MaxConcurrentTasks <= 0 {
		repo.MaxConcurrentTasks = 1
	}
	if repo.DefaultMaxRepairs <= 0 {
		repo.DefaultMaxRepairs = 2
	}
	repo.CreatedAt = now
	repo.UpdatedAt = now
	m.repos[repo.ID] = repo
	return repo, nil
}

func (m *MemoryStore) GetRepository(_ context.Context, id string) (domain.Repository, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	repo, ok := m.repos[id]
	if !ok {
		return domain.Repository{}, ErrNotFound
	}
	return repo, nil
}

func (m *MemoryStore) GetRepositoryBySlug(_ context.Context, fullName string) (domain.Repository, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, repo := range m.repos {
		if strings.EqualFold(repo.FullName, fullName) {
			return repo, nil
		}
	}
	return domain.Repository{}, ErrNotFound
}

func (m *MemoryStore) ListRepositories(_ context.Context) ([]domain.Repository, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]domain.Repository, 0, len(m.repos))
	for _, repo := range m.repos {
		out = append(out, repo)
	}
	slices.SortFunc(out, func(a, b domain.Repository) int {
		return strings.Compare(a.FullName, b.FullName)
	})
	return out, nil
}

func (m *MemoryStore) UpdateRepositoryOnboarding(
	_ context.Context,
	update RepositoryOnboardingUpdate,
) (domain.Repository, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	repo, ok := m.repos[update.RepositoryID]
	if !ok {
		return domain.Repository{}, ErrNotFound
	}
	if update.MirrorPath != "" {
		repo.MirrorPath = update.MirrorPath
	}
	if update.OnboardingStatus != "" {
		repo.OnboardingStatus = update.OnboardingStatus
	}
	if update.BaselineStatus != "" {
		repo.BaselineStatus = update.BaselineStatus
	}
	if update.Profile != nil {
		repo.Profile = update.Profile
	}
	if update.LastOnboardedAt != nil {
		repo.LastOnboardedAt = update.LastOnboardedAt
	}
	repo.UpdatedAt = time.Now().UTC()
	m.repos[repo.ID] = repo
	return repo, nil
}

func (m *MemoryStore) EnqueueWorkflowRun(_ context.Context, run domain.WorkflowRun) (domain.WorkflowRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()
	if run.ID == "" {
		run.ID = domain.NewID("wfr")
	}
	if run.Status == "" {
		run.Status = domain.WorkflowPending
	}
	if run.MaxAttempts <= 0 {
		run.MaxAttempts = 3
	}
	if len(run.InputJSON) == 0 {
		run.InputJSON = []byte("{}")
	}
	if run.NextRunAt.IsZero() {
		run.NextRunAt = now
	}
	if run.StartedAt.IsZero() {
		run.StartedAt = now
	}
	run.UpdatedAt = now
	m.workflowRuns[run.ID] = run
	return run, nil
}

func (m *MemoryStore) GetWorkflowRun(_ context.Context, id string) (domain.WorkflowRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	run, ok := m.workflowRuns[id]
	if !ok {
		return domain.WorkflowRun{}, ErrNotFound
	}
	return run, nil
}

func (m *MemoryStore) ListWorkflowRuns(_ context.Context, limit int) ([]domain.WorkflowRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]domain.WorkflowRun, 0, len(m.workflowRuns))
	for _, run := range m.workflowRuns {
		out = append(out, run)
	}
	slices.SortFunc(out, func(a, b domain.WorkflowRun) int {
		if a.StartedAt.After(b.StartedAt) {
			return -1
		}
		if a.StartedAt.Before(b.StartedAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *MemoryStore) ClaimNextWorkflowRun(
	_ context.Context,
	workerID string,
	leaseDuration time.Duration,
) (domain.WorkflowRun, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now().UTC()

	// Count currently active (non-expired) running workflows per repository for fairness/backpressure.
	activeByRepo := map[string]int{}
	for _, run := range m.workflowRuns {
		if run.Status == domain.WorkflowRunning &&
			run.RepositoryID != "" &&
			(run.LeaseExpiresAt == nil || !run.LeaseExpiresAt.Before(now)) {
			activeByRepo[run.RepositoryID]++
		}
	}

	var candidates []domain.WorkflowRun
	for _, run := range m.workflowRuns {
		isPendingReady := run.Status == domain.WorkflowPending && !run.NextRunAt.After(now)
		isExpiredLease := run.Status == domain.WorkflowRunning &&
			run.LeaseExpiresAt != nil &&
			run.LeaseExpiresAt.Before(now)
		if !isPendingReady && !isExpiredLease {
			continue
		}
		if run.RepositoryID != "" {
			limit := 1
			if repo, ok := m.repos[run.RepositoryID]; ok && repo.MaxConcurrentTasks > 0 {
				limit = repo.MaxConcurrentTasks
			}
			if activeByRepo[run.RepositoryID] >= limit {
				continue
			}
		}
		candidates = append(candidates, run)
	}
	if len(candidates) == 0 {
		return domain.WorkflowRun{}, false, nil
	}

	slices.SortFunc(candidates, func(a, b domain.WorkflowRun) int {
		if a.Priority != b.Priority {
			return b.Priority - a.Priority // higher priority first
		}
		if a.NextRunAt.Before(b.NextRunAt) {
			return -1
		}
		if a.NextRunAt.After(b.NextRunAt) {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})

	chosen := candidates[0]
	exp := now.Add(leaseDuration)
	chosen.Status = domain.WorkflowRunning
	chosen.LeaseOwner = workerID
	chosen.LeaseExpiresAt = &exp
	chosen.Attempt++
	chosen.UpdatedAt = now
	m.workflowRuns[chosen.ID] = chosen
	return chosen, true, nil
}

func (m *MemoryStore) HeartbeatWorkflowRun(
	_ context.Context,
	runID string,
	workerID string,
	leaseDuration time.Duration,
) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	run, ok := m.workflowRuns[runID]
	if !ok {
		return false, ErrNotFound
	}
	if run.LeaseOwner == workerID && run.Status == domain.WorkflowRunning {
		exp := time.Now().UTC().Add(leaseDuration)
		run.LeaseExpiresAt = &exp
		run.UpdatedAt = time.Now().UTC()
		m.workflowRuns[runID] = run
	}
	return run.CancelRequested, nil
}

func (m *MemoryStore) CompleteWorkflowRun(_ context.Context, runID string, outputJSON []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	run, ok := m.workflowRuns[runID]
	if !ok {
		return ErrNotFound
	}
	now := time.Now().UTC()
	run.Status = domain.WorkflowCompleted
	run.OutputJSON = slices.Clone(outputJSON)
	run.ErrorMessage = ""
	run.LeaseOwner = ""
	run.LeaseExpiresAt = nil
	run.UpdatedAt = now
	run.CompletedAt = &now
	m.workflowRuns[runID] = run
	return nil
}

func (m *MemoryStore) FailWorkflowRun(_ context.Context, runID, errMsg string, retryAt *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	run, ok := m.workflowRuns[runID]
	if !ok {
		return ErrNotFound
	}
	now := time.Now().UTC()
	run.ErrorMessage = errMsg
	run.LeaseOwner = ""
	run.LeaseExpiresAt = nil
	run.UpdatedAt = now

	if retryAt != nil {
		run.Status = domain.WorkflowPending
		run.NextRunAt = *retryAt
	} else {
		run.Status = domain.WorkflowFailed
		run.CompletedAt = &now
	}
	m.workflowRuns[runID] = run
	return nil
}

func (m *MemoryStore) PauseWorkflowRun(_ context.Context, runID, waitingStep string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	run, ok := m.workflowRuns[runID]
	if !ok {
		return ErrNotFound
	}
	run.Status = domain.WorkflowWaitingSignal
	run.CurrentStep = waitingStep
	run.LeaseOwner = ""
	run.LeaseExpiresAt = nil
	run.UpdatedAt = time.Now().UTC()
	m.workflowRuns[runID] = run
	return nil
}

func (m *MemoryStore) MarkWorkflowRunCancelled(_ context.Context, runID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	run, ok := m.workflowRuns[runID]
	if !ok {
		return ErrNotFound
	}
	now := time.Now().UTC()
	run.Status = domain.WorkflowCancelled
	run.CancelRequested = true
	run.LeaseOwner = ""
	run.LeaseExpiresAt = nil
	run.UpdatedAt = now
	run.CompletedAt = &now
	m.workflowRuns[runID] = run
	return nil
}

func (m *MemoryStore) RequestCancelWorkflowRun(_ context.Context, runID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	run, ok := m.workflowRuns[runID]
	if !ok {
		return ErrNotFound
	}
	now := time.Now().UTC()
	run.CancelRequested = true
	if run.Status == domain.WorkflowPending || run.Status == domain.WorkflowWaitingSignal {
		run.Status = domain.WorkflowCancelled
		run.CompletedAt = &now
	}
	run.UpdatedAt = now
	m.workflowRuns[runID] = run
	return nil
}

func (m *MemoryStore) GetWorkflowStep(_ context.Context, runID, stepName string) (domain.WorkflowStep, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	stepsByName, ok := m.workflowSteps[runID]
	if !ok {
		return domain.WorkflowStep{}, ErrNotFound
	}
	step, ok := stepsByName[stepName]
	if !ok {
		return domain.WorkflowStep{}, ErrNotFound
	}
	return step, nil
}

func (m *MemoryStore) ListWorkflowSteps(_ context.Context, runID string) ([]domain.WorkflowStep, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	stepsByName := m.workflowSteps[runID]
	out := make([]domain.WorkflowStep, 0, len(stepsByName))
	for _, s := range stepsByName {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b domain.WorkflowStep) int {
		if a.StartedAt.Before(b.StartedAt) {
			return -1
		}
		if a.StartedAt.After(b.StartedAt) {
			return 1
		}
		return strings.Compare(a.StepName, b.StepName)
	})
	return out, nil
}

func (m *MemoryStore) RecordWorkflowStepStart(_ context.Context, runID, stepName string) (domain.WorkflowStep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.workflowSteps[runID] == nil {
		m.workflowSteps[runID] = map[string]domain.WorkflowStep{}
	}
	now := time.Now().UTC()
	existing, exists := m.workflowSteps[runID][stepName]
	if exists {
		existing.Attempt++
		existing.Status = domain.WorkflowStepRunning
		existing.ErrorMessage = ""
		existing.CompletedAt = nil
		m.workflowSteps[runID][stepName] = existing
	} else {
		existing = domain.WorkflowStep{
			ID:            domain.NewID("wfs"),
			WorkflowRunID: runID,
			StepName:      stepName,
			Attempt:       1,
			Status:        domain.WorkflowStepRunning,
			StartedAt:     now,
		}
		m.workflowSteps[runID][stepName] = existing
	}

	if run, ok := m.workflowRuns[runID]; ok {
		run.CurrentStep = stepName
		run.UpdatedAt = now
		m.workflowRuns[runID] = run
	}
	return existing, nil
}

func (m *MemoryStore) RecordWorkflowStepComplete(
	_ context.Context,
	runID string,
	stepName string,
	outputJSON []byte,
) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	stepsByName := m.workflowSteps[runID]
	step, ok := stepsByName[stepName]
	if !ok {
		return ErrNotFound
	}
	now := time.Now().UTC()
	step.Status = domain.WorkflowStepCompleted
	step.OutputJSON = slices.Clone(outputJSON)
	step.ErrorMessage = ""
	step.CompletedAt = &now
	stepsByName[stepName] = step
	return nil
}

func (m *MemoryStore) RecordWorkflowStepFailed(_ context.Context, runID, stepName, errMsg string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	stepsByName := m.workflowSteps[runID]
	step, ok := stepsByName[stepName]
	if !ok {
		return ErrNotFound
	}
	now := time.Now().UTC()
	step.Status = domain.WorkflowStepFailed
	step.ErrorMessage = errMsg
	step.CompletedAt = &now
	stepsByName[stepName] = step
	return nil
}

func (m *MemoryStore) SendWorkflowSignal(
	_ context.Context,
	runID string,
	signalName string,
	payloadJSON []byte,
) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	run, ok := m.workflowRuns[runID]
	if !ok {
		return ErrNotFound
	}

	now := time.Now().UTC()
	if len(payloadJSON) == 0 {
		payloadJSON = []byte("{}")
	}
	sig := domain.WorkflowSignal{
		ID:            domain.NewID("sig"),
		WorkflowRunID: runID,
		SignalName:    signalName,
		PayloadJSON:   slices.Clone(payloadJSON),
		CreatedAt:     now,
	}
	m.workflowSignals[runID] = append(m.workflowSignals[runID], sig)

	if run.Status == domain.WorkflowWaitingSignal {
		run.Status = domain.WorkflowPending
		run.NextRunAt = now
		run.UpdatedAt = now
		m.workflowRuns[runID] = run
	}
	return nil
}

func (m *MemoryStore) ConsumeWorkflowSignal(
	_ context.Context,
	runID string,
	signalName string,
) (domain.WorkflowSignal, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	sigs := m.workflowSignals[runID]
	for i := range sigs {
		if sigs[i].SignalName == signalName && sigs[i].ConsumedAt == nil {
			now := time.Now().UTC()
			sigs[i].ConsumedAt = &now
			m.workflowSignals[runID] = sigs
			return sigs[i], true, nil
		}
	}
	return domain.WorkflowSignal{}, false, nil
}

func (m *MemoryStore) CreateWorkspace(_ context.Context, ws domain.Workspace) (domain.Workspace, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if ws.ID == "" {
		ws.ID = domain.NewID("ws")
	}
	if ws.CreatedAt.IsZero() {
		ws.CreatedAt = time.Now().UTC()
	}
	m.workspaces[ws.ID] = ws
	return ws, nil
}

func (m *MemoryStore) UpdateWorkspaceStatus(_ context.Context, id string, status domain.WorkspaceStatus) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	ws, ok := m.workspaces[id]
	if !ok {
		return ErrNotFound
	}
	ws.Status = status
	if status == domain.WorkspaceCleaned {
		now := time.Now().UTC()
		ws.CleanedAt = &now
	}
	m.workspaces[id] = ws
	return nil
}

func (m *MemoryStore) UpsertVerificationRun(
	_ context.Context,
	run domain.VerificationRun,
) (domain.VerificationRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if existingID, ok := m.verificationByIK[run.IdempotencyKey]; ok {
		existing := m.verificationRuns[existingID]
		existing.Status = run.Status
		existing.HeadSHA = run.HeadSHA
		existing.Report = run.Report
		m.verificationRuns[existingID] = existing
		return existing, nil
	}

	if run.ID == "" {
		run.ID = domain.NewID("vrun")
	}
	if run.CreatedAt.IsZero() {
		run.CreatedAt = time.Now().UTC()
	}
	m.verificationRuns[run.ID] = run
	m.verificationByIK[run.IdempotencyKey] = run.ID
	return run, nil
}

func (m *MemoryStore) GetLatestVerificationRun(
	_ context.Context,
	repositoryID string,
	kind string,
) (domain.VerificationRun, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var latest domain.VerificationRun
	found := false
	for _, run := range m.verificationRuns {
		if run.RepositoryID != repositoryID {
			continue
		}
		if kind != "" && run.Kind != kind {
			continue
		}
		if !found || run.CreatedAt.After(latest.CreatedAt) {
			latest = run
			found = true
		}
	}
	if !found {
		return domain.VerificationRun{}, ErrNotFound
	}
	return latest, nil
}

func (m *MemoryStore) CreateArtifact(_ context.Context, artifact domain.Artifact) (domain.Artifact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if artifact.ID == "" {
		artifact.ID = domain.NewID("art")
	}
	if artifact.CreatedAt.IsZero() {
		artifact.CreatedAt = time.Now().UTC()
	}
	m.artifacts[artifact.ID] = artifact
	return artifact, nil
}
