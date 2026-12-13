package store

import (
	"context"
	"errors"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
	"github.com/rahul-rawat/engineering-factory/internal/domain"
)

var (
	ErrNotFound          = errors.New("not found")
	ErrInvalidTransition = errors.New("invalid state transition")
)

type TaskFilter struct {
	RepositoryID string
	Status       domain.TaskStatus
	Limit        int
}

// RepositoryOnboardingUpdate captures persisted Stage 1 onboarding outcomes.
type RepositoryOnboardingUpdate struct {
	RepositoryID     string
	MirrorPath       string
	OnboardingStatus domain.OnboardingStatus
	BaselineStatus   domain.BaselineStatus
	Profile          *contracts.RepoProfile
	LastOnboardedAt  *time.Time
}

// WorkflowStore defines durable workflow persistence used by internal/engine.
type WorkflowStore interface {
	EnqueueWorkflowRun(ctx context.Context, run domain.WorkflowRun) (domain.WorkflowRun, error)
	GetWorkflowRun(ctx context.Context, id string) (domain.WorkflowRun, error)
	ListWorkflowRuns(ctx context.Context, limit int) ([]domain.WorkflowRun, error)
	ClaimNextWorkflowRun(ctx context.Context, workerID string, leaseDuration time.Duration) (domain.WorkflowRun, bool, error)
	HeartbeatWorkflowRun(ctx context.Context, runID, workerID string, leaseDuration time.Duration) (bool, error)
	CompleteWorkflowRun(ctx context.Context, runID string, outputJSON []byte) error
	FailWorkflowRun(ctx context.Context, runID, errMsg string, retryAt *time.Time) error
	PauseWorkflowRun(ctx context.Context, runID, waitingStep string) error
	MarkWorkflowRunCancelled(ctx context.Context, runID string) error
	RequestCancelWorkflowRun(ctx context.Context, runID string) error

	GetWorkflowStep(ctx context.Context, runID, stepName string) (domain.WorkflowStep, error)
	ListWorkflowSteps(ctx context.Context, runID string) ([]domain.WorkflowStep, error)
	RecordWorkflowStepStart(ctx context.Context, runID, stepName string) (domain.WorkflowStep, error)
	RecordWorkflowStepComplete(ctx context.Context, runID, stepName string, outputJSON []byte) error
	RecordWorkflowStepFailed(ctx context.Context, runID, stepName, errMsg string) error

	SendWorkflowSignal(ctx context.Context, runID, signalName string, payloadJSON []byte) error
	ConsumeWorkflowSignal(ctx context.Context, runID, signalName string) (domain.WorkflowSignal, bool, error)
}

// Store is the persistence contract implemented by PostgresStore and MemoryStore.
type Store interface {
	WorkflowStore

	EnsureDefaultProject(ctx context.Context) (domain.Project, error)
	UpsertRepository(ctx context.Context, repo domain.Repository) (domain.Repository, error)
	GetRepository(ctx context.Context, id string) (domain.Repository, error)
	GetRepositoryBySlug(ctx context.Context, fullName string) (domain.Repository, error)
	ListRepositories(ctx context.Context) ([]domain.Repository, error)
	UpdateRepositoryOnboarding(ctx context.Context, update RepositoryOnboardingUpdate) (domain.Repository, error)
	UpdateRepositoryPolicy(ctx context.Context, repoID string, policy domain.RepoPolicy) (domain.Repository, error)

	CreateWorkspace(ctx context.Context, ws domain.Workspace) (domain.Workspace, error)
	UpdateWorkspaceStatus(ctx context.Context, id string, status domain.WorkspaceStatus) error
	ListExpiredWorkspaces(ctx context.Context, readyCutoff, failedCutoff time.Time) ([]domain.Workspace, error)

	UpsertVerificationRun(ctx context.Context, run domain.VerificationRun) (domain.VerificationRun, error)
	GetLatestVerificationRun(ctx context.Context, repositoryID, kind string) (domain.VerificationRun, error)

	CreateArtifact(ctx context.Context, artifact domain.Artifact) (domain.Artifact, error)
	GetLatestArtifactByWorkflow(ctx context.Context, workflowRunID, kind string) (domain.Artifact, error)

	UpsertIssue(ctx context.Context, issue domain.Issue) (domain.Issue, error)
	GetIssue(ctx context.Context, id string) (domain.Issue, error)

	CreateTask(ctx context.Context, task domain.Task) (domain.Task, error)
	GetTask(ctx context.Context, id string) (domain.Task, error)
	ListTasks(ctx context.Context, filter TaskFilter) ([]domain.Task, error)
	AttachTaskWorkflowRun(ctx context.Context, taskID, workflowRunID string) error
	UpdateTaskBranch(ctx context.Context, taskID, branchName string) error
	IncrementTaskRepairAttempts(ctx context.Context, taskID string) (int, error)
	UpdateTaskStatus(ctx context.Context, taskID string, next domain.TaskStatus) (domain.Task, error)

	CreateImplementationPlan(ctx context.Context, plan domain.ImplementationPlanRecord) (domain.ImplementationPlanRecord, error)
	GetLatestImplementationPlan(ctx context.Context, taskID string) (domain.ImplementationPlanRecord, error)
	UpdateImplementationPlanDecision(
		ctx context.Context,
		planID string,
		status domain.PlanStatus,
		reviewer string,
		comment string,
	) (domain.ImplementationPlanRecord, error)

	UpsertAgentRun(ctx context.Context, run domain.AgentRun) (domain.AgentRun, error)
	ListAgentRunsByTask(ctx context.Context, taskID string) ([]domain.AgentRun, error)
	ListVerificationRunsByTask(ctx context.Context, taskID string) ([]domain.VerificationRun, error)

	UpsertReview(ctx context.Context, rev domain.ReviewRecord) (domain.ReviewRecord, error)
	GetLatestReviewByTask(ctx context.Context, taskID string) (domain.ReviewRecord, error)

	UpsertPullRequest(ctx context.Context, pr domain.PullRequestRecord) (domain.PullRequestRecord, error)
	GetPullRequestByTask(ctx context.Context, taskID string) (domain.PullRequestRecord, error)
	GetPullRequestByNumber(ctx context.Context, repositoryID string, prNumber int) (domain.PullRequestRecord, error)

	AppendTaskLog(ctx context.Context, entry domain.TaskLogEvent) (domain.TaskLogEvent, error)
	ListTaskLogs(ctx context.Context, taskID string, afterID int64, limit int) ([]domain.TaskLogEvent, error)

	ComputeMetrics(ctx context.Context) (domain.FactoryMetrics, error)
	GetSpendSince(ctx context.Context, since time.Time) (float64, error)

	CreateTriggerRule(ctx context.Context, rule domain.TriggerRule) (domain.TriggerRule, error)
	GetTriggerRule(ctx context.Context, id string) (domain.TriggerRule, error)
	ListTriggerRules(ctx context.Context, repositoryID string) ([]domain.TriggerRule, error)
	ListEnabledTriggerRulesBySource(ctx context.Context, source domain.TriggerSource) ([]domain.TriggerRule, error)
	UpdateTriggerRule(ctx context.Context, rule domain.TriggerRule) (domain.TriggerRule, error)
	MarkTriggerRuleTriggered(ctx context.Context, id string, at time.Time) error
	DeleteTriggerRule(ctx context.Context, id string) error

	RecordTriggerEvent(ctx context.Context, ev domain.TriggerEvent) (domain.TriggerEvent, error)
	HasRecentAcceptedTriggerEvent(ctx context.Context, ruleID, dedupeKey string, since time.Time) (bool, error)
	ListTriggerEvents(ctx context.Context, limit int) ([]domain.TriggerEvent, error)
}
