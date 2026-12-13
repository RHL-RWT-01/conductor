package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/rahul-rawat/engineering-factory/internal/contracts"
)

type OnboardingStatus string

const (
	OnboardingPending   OnboardingStatus = "pending"
	OnboardingRunning   OnboardingStatus = "running"
	OnboardingCompleted OnboardingStatus = "completed"
	OnboardingFailed    OnboardingStatus = "failed"
)

type BaselineStatus string

const (
	BaselineNotRun BaselineStatus = "not_run"
	BaselinePassed BaselineStatus = "passed"
	BaselineFailed BaselineStatus = "failed"
	BaselineError  BaselineStatus = "error"
)

type WorkspaceStatus string

const (
	WorkspaceCreating WorkspaceStatus = "creating"
	WorkspaceReady    WorkspaceStatus = "ready"
	WorkspaceInUse    WorkspaceStatus = "in_use"
	WorkspaceCleaned  WorkspaceStatus = "cleaned"
	WorkspaceFailed   WorkspaceStatus = "failed"
)

type TaskStatus string

const (
	TaskQueued               TaskStatus = "queued"
	TaskAnalyzing            TaskStatus = "analyzing"
	TaskAwaitingPlanApproval TaskStatus = "awaiting_plan_approval"
	TaskRejected             TaskStatus = "rejected"
	TaskImplementing         TaskStatus = "implementing"
	TaskVerifying            TaskStatus = "verifying"
	TaskRepairing            TaskStatus = "repairing"
	TaskReviewing            TaskStatus = "reviewing"
	TaskCreatingPR           TaskStatus = "creating_pr"
	TaskPRCreated            TaskStatus = "pr_created"
	TaskNeedsHuman           TaskStatus = "needs_human"
	TaskFailed               TaskStatus = "failed"
	TaskCancelled            TaskStatus = "cancelled"
)

type WorkflowRunStatus string

const (
	WorkflowPending       WorkflowRunStatus = "pending"
	WorkflowRunning       WorkflowRunStatus = "running"
	WorkflowWaitingSignal WorkflowRunStatus = "waiting_signal"
	WorkflowCompleted     WorkflowRunStatus = "completed"
	WorkflowFailed        WorkflowRunStatus = "failed"
	WorkflowCancelled     WorkflowRunStatus = "cancelled"
)

type WorkflowStepStatus string

const (
	WorkflowStepRunning   WorkflowStepStatus = "running"
	WorkflowStepCompleted WorkflowStepStatus = "completed"
	WorkflowStepFailed    WorkflowStepStatus = "failed"
)

type PlanStatus string

const (
	PlanPendingApproval PlanStatus = "pending_approval"
	PlanApproved        PlanStatus = "approved"
	PlanRejected        PlanStatus = "rejected"
)

type Issue struct {
	ID             string    `json:"id"`
	RepositoryID   string    `json:"repository_id"`
	ExternalNumber *int      `json:"external_number,omitempty"`
	Title          string    `json:"title"`
	Body           string    `json:"body"`
	URL            string    `json:"url,omitempty"`
	State          string    `json:"state"`
	Source         string    `json:"source"` // "github" | "manual"
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type Task struct {
	ID                string       `json:"id"`
	RepositoryID      string       `json:"repository_id"`
	IssueID           string       `json:"issue_id,omitempty"`
	WorkflowRunID     string       `json:"workflow_run_id,omitempty"`
	ParentTaskID      string       `json:"parent_task_id,omitempty"`
	PRNumber          int          `json:"pr_number,omitempty"`
	Title             string       `json:"title"`
	Description       string       `json:"description"`
	Status            TaskStatus   `json:"status"`
	AutonomyMode      AutonomyMode `json:"autonomy_mode"`
	OriginTriggerID   string       `json:"origin_trigger_id,omitempty"`
	RecursionDepth    int          `json:"recursion_depth"`
	BranchName        string       `json:"branch_name,omitempty"`
	AgentProvider     string       `json:"agent_provider,omitempty"`
	AgentModel        string       `json:"agent_model,omitempty"`
	PlannerModel      string       `json:"planner_model,omitempty"`
	ReviewerModel     string       `json:"reviewer_model,omitempty"`
	Priority          int          `json:"priority"`
	MaxRepairAttempts int          `json:"max_repair_attempts"`
	RepairAttempts    int          `json:"repair_attempts"`
	CreatedAt         time.Time    `json:"created_at"`
	UpdatedAt         time.Time    `json:"updated_at"`
}

// TaskLogEvent represents a single durable, streamable execution log line for a task.
type TaskLogEvent struct {
	ID            int64     `json:"id"`
	TaskID        string    `json:"task_id"`
	WorkflowRunID string    `json:"workflow_run_id,omitempty"`
	Stream        string    `json:"stream"` // workflow | agent | verify | review
	Level         string    `json:"level"`  // info | warn | error | stdout | stderr
	Message       string    `json:"message"`
	CreatedAt     time.Time `json:"created_at"`
}

type ImplementationPlanRecord struct {
	ID                 string                       `json:"id"`
	TaskID             string                       `json:"task_id"`
	WorkflowRunID      string                       `json:"workflow_run_id,omitempty"`
	Version            int                          `json:"version"`
	Status             PlanStatus                   `json:"status"`
	Plan               contracts.ImplementationPlan `json:"plan"`
	ContextSummaryJSON []byte                       `json:"context_summary_json,omitempty"`
	Provider           string                       `json:"provider"`
	Model              string                       `json:"model"`
	InputTokens        int64                        `json:"input_tokens"`
	OutputTokens       int64                        `json:"output_tokens"`
	ReviewedBy         string                       `json:"reviewed_by,omitempty"`
	ReviewComment      string                       `json:"review_comment,omitempty"`
	ReviewedAt         *time.Time                   `json:"reviewed_at,omitempty"`
	CreatedAt          time.Time                    `json:"created_at"`
}

// PlanDecision is the durable signal payload sent when a human approves, rejects, or requests revisions on a plan.
type PlanDecision struct {
	Approved bool   `json:"approved"`
	Action   string `json:"action,omitempty"` // "approve" | "reject" | "revise" (optional; falls back to Approved bool)
	Reviewer string `json:"reviewer,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

func (d PlanDecision) EffectiveAction() string {
	switch d.Action {
	case "approve", "reject", "revise":
		return d.Action
	}
	if d.Approved {
		return "approve"
	}
	return "reject"
}

// TaskDiff is the persisted unified diff artifact served to the built-in Dashboard Diff viewer.
type TaskDiff struct {
	TaskID       string               `json:"task_id"`
	HeadSHA      string               `json:"head_sha"`
	BaseSHA      string               `json:"base_sha"`
	BranchName   string               `json:"branch_name,omitempty"`
	ChangedFiles []string             `json:"changed_files"`
	DiffStats    *contracts.DiffStats `json:"diff_stats,omitempty"`
	Diff         string               `json:"diff"`
	Truncated    bool                 `json:"truncated"`
}

type AgentRun struct {
	ID               string    `json:"id"`
	IdempotencyKey   string    `json:"idempotency_key"`
	TaskID           string    `json:"task_id"`
	WorkflowRunID    string    `json:"workflow_run_id,omitempty"`
	WorkspaceID      string    `json:"workspace_id,omitempty"`
	Phase            string    `json:"phase"` // "implement" | "repair" | "inspect"
	Attempt          int       `json:"attempt"`
	Provider         string    `json:"provider"`
	Model            string    `json:"model"`
	Status           string    `json:"status"`
	Summary          string    `json:"summary"`
	ChangedFiles     []string  `json:"changed_files"`
	Commits          []string  `json:"commits"`
	InputTokens      int64     `json:"input_tokens"`
	OutputTokens     int64     `json:"output_tokens"`
	EstimatedCostUSD float64   `json:"estimated_cost_usd"`
	DurationMS       int64     `json:"duration_ms"`
	RawLogURI        string    `json:"raw_log_uri,omitempty"`
	ErrorMessage     string    `json:"error_message,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

type ReviewRecord struct {
	ID             string                 `json:"id"`
	IdempotencyKey string                 `json:"idempotency_key"`
	TaskID         string                 `json:"task_id"`
	WorkflowRunID  string                 `json:"workflow_run_id,omitempty"`
	Verdict        string                 `json:"verdict"`
	Provider       string                 `json:"provider"`
	Model          string                 `json:"model"`
	Report         contracts.ReviewReport `json:"report"`
	CreatedAt      time.Time              `json:"created_at"`
}

type PullRequestRecord struct {
	ID             string    `json:"id"`
	IdempotencyKey string    `json:"idempotency_key"`
	RepositoryID   string    `json:"repository_id"`
	TaskID         string    `json:"task_id"`
	WorkflowRunID  string    `json:"workflow_run_id,omitempty"`
	PRNumber       int       `json:"pr_number"`
	URL            string    `json:"url"`
	HeadBranch     string    `json:"head_branch"`
	BaseBranch     string    `json:"base_branch"`
	HeadSHA        string    `json:"head_sha"`
	State          string    `json:"state"`
	Draft          bool      `json:"draft"`
	CreatedAt      time.Time `json:"created_at"`
}

type Project struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// MCPServerConfig declares an approved MCP server injected into harness runs from .factory.yaml.
type MCPServerConfig struct {
	Command string            `json:"command,omitempty" yaml:"command,omitempty"`
	Args    []string          `json:"args,omitempty" yaml:"args,omitempty"`
	URL     string            `json:"url,omitempty" yaml:"url,omitempty"`
	Env     map[string]string `json:"env,omitempty" yaml:"env,omitempty"`
}

// RepoOverrideConfig allows pinning sandbox image, commands, skills, instructions, and MCP servers.
type RepoOverrideConfig struct {
	SandboxImage      string                     `json:"sandbox_image,omitempty" yaml:"sandbox_image,omitempty"`
	BootstrapCommands []string                   `json:"bootstrap_commands,omitempty" yaml:"bootstrap_commands,omitempty"`
	Checks            []contracts.CheckSpec      `json:"checks,omitempty" yaml:"checks,omitempty"`
	Instructions      string                     `json:"instructions,omitempty" yaml:"instructions,omitempty"`
	Skills            []string                   `json:"skills,omitempty" yaml:"skills,omitempty"`
	MCPServers        map[string]MCPServerConfig `json:"mcp_servers,omitempty" yaml:"mcp_servers,omitempty"`
}

type Repository struct {
	ID                   string                 `json:"id"`
	ProjectID            string                 `json:"project_id"`
	Owner                string                 `json:"owner"`
	Name                 string                 `json:"name"`
	FullName             string                 `json:"full_name"`
	CloneURL             string                 `json:"clone_url"`
	DefaultBranch        string                 `json:"default_branch"`
	MirrorPath           string                 `json:"mirror_path"`
	OnboardingStatus     OnboardingStatus       `json:"onboarding_status"`
	BaselineStatus       BaselineStatus         `json:"baseline_status"`
	MaxConcurrentTasks   int                    `json:"max_concurrent_tasks"`
	DefaultMaxRepairs    int                    `json:"default_max_repairs"`
	DefaultAgentProvider string                 `json:"default_agent_provider,omitempty"`
	DefaultAgentModel    string                 `json:"default_agent_model,omitempty"`
	DefaultPlannerModel  string                 `json:"default_planner_model,omitempty"`
	DefaultReviewerModel string                 `json:"default_reviewer_model,omitempty"`
	Profile              *contracts.RepoProfile `json:"profile,omitempty"`
	OverrideConfig       *RepoOverrideConfig    `json:"override_config,omitempty"`
	LastOnboardedAt      *time.Time             `json:"last_onboarded_at,omitempty"`
	CreatedAt            time.Time              `json:"created_at"`
	UpdatedAt            time.Time              `json:"updated_at"`
}

type RepoPolicy struct {
	MaxConcurrentTasks   int    `json:"max_concurrent_tasks"`
	DefaultMaxRepairs    int    `json:"default_max_repairs"`
	DefaultAgentProvider string `json:"default_agent_provider,omitempty"`
	DefaultAgentModel    string `json:"default_agent_model,omitempty"`
	DefaultPlannerModel  string `json:"default_planner_model,omitempty"`
	DefaultReviewerModel string `json:"default_reviewer_model,omitempty"`
}

// FactoryMetrics captures Section 14 reliability, quality, speed, and cost indicators.
type FactoryMetrics struct {
	TotalRepositories           int     `json:"total_repositories"`
	TotalTasks                  int     `json:"total_tasks"`
	PRCreatedCount              int     `json:"pr_created_count"`
	NeedsHumanCount             int     `json:"needs_human_count"`
	FailedCount                 int     `json:"failed_count"`
	RejectedCount               int     `json:"rejected_count"`
	IssueToPRCompletionRate     float64 `json:"issue_to_pr_completion_rate"`
	VerificationRunsTotal       int     `json:"verification_runs_total"`
	VerificationPassRate        float64 `json:"verification_pass_rate"`
	FirstPassVerificationRate   float64 `json:"first_pass_verification_rate"`
	AvgRepairAttemptsPerTask    float64 `json:"avg_repair_attempts_per_task"`
	TotalEstimatedCostUSD       float64 `json:"total_estimated_cost_usd"`
	AvgCostPerSuccessfulTaskUSD float64 `json:"avg_cost_per_successful_task_usd"`
	AvgTimeToPRSeconds          float64 `json:"avg_time_to_pr_seconds"`
}

type WorkflowRun struct {
	ID              string            `json:"id"`
	Kind            string            `json:"kind"`
	RepositoryID    string            `json:"repository_id,omitempty"`
	TaskID          string            `json:"task_id,omitempty"`
	Status          WorkflowRunStatus `json:"status"`
	CurrentStep     string            `json:"current_step,omitempty"`
	Priority        int               `json:"priority"`
	InputJSON       []byte            `json:"input_json,omitempty"`
	OutputJSON      []byte            `json:"output_json,omitempty"`
	Attempt         int               `json:"attempt"`
	MaxAttempts     int               `json:"max_attempts"`
	NextRunAt       time.Time         `json:"next_run_at"`
	LeaseOwner      string            `json:"lease_owner,omitempty"`
	LeaseExpiresAt  *time.Time        `json:"lease_expires_at,omitempty"`
	CancelRequested bool              `json:"cancel_requested"`
	ErrorMessage    string            `json:"error_message,omitempty"`
	StartedAt       time.Time         `json:"started_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
	CompletedAt     *time.Time        `json:"completed_at,omitempty"`
}

type WorkflowStep struct {
	ID            string             `json:"id"`
	WorkflowRunID string             `json:"workflow_run_id"`
	StepName      string             `json:"step_name"`
	Attempt       int                `json:"attempt"`
	Status        WorkflowStepStatus `json:"status"`
	OutputJSON    []byte             `json:"output_json,omitempty"`
	ErrorMessage  string             `json:"error_message,omitempty"`
	StartedAt     time.Time          `json:"started_at"`
	CompletedAt   *time.Time         `json:"completed_at,omitempty"`
}

type WorkflowSignal struct {
	ID            string     `json:"id"`
	WorkflowRunID string     `json:"workflow_run_id"`
	SignalName    string     `json:"signal_name"`
	PayloadJSON   []byte     `json:"payload_json,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
	ConsumedAt    *time.Time `json:"consumed_at,omitempty"`
}

type Workspace struct {
	ID            string          `json:"id"`
	RepositoryID  string          `json:"repository_id"`
	WorkflowRunID string          `json:"workflow_run_id,omitempty"`
	Path          string          `json:"path"`
	BranchName    string          `json:"branch_name"`
	BaseSHA       string          `json:"base_sha"`
	Status        WorkspaceStatus `json:"status"`
	CreatedAt     time.Time       `json:"created_at"`
	CleanedAt     *time.Time      `json:"cleaned_at,omitempty"`
}

type VerificationRun struct {
	ID             string                       `json:"id"`
	IdempotencyKey string                       `json:"idempotency_key"`
	RepositoryID   string                       `json:"repository_id"`
	WorkflowRunID  string                       `json:"workflow_run_id,omitempty"`
	TaskID         string                       `json:"task_id,omitempty"`
	Kind           string                       `json:"kind"` // "baseline" | "task"
	Status         contracts.VerificationStatus `json:"status"`
	HeadSHA        string                       `json:"head_sha"`
	Report         contracts.VerificationReport `json:"report"`
	CreatedAt      time.Time                    `json:"created_at"`
}

type Artifact struct {
	ID            string    `json:"id"`
	RepositoryID  string    `json:"repository_id,omitempty"`
	WorkflowRunID string    `json:"workflow_run_id,omitempty"`
	Kind          string    `json:"kind"`
	SchemaVersion string    `json:"schema_version,omitempty"`
	ContentType   string    `json:"content_type"`
	StorageURI    string    `json:"storage_uri,omitempty"`
	ContentJSON   []byte    `json:"content_json,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
}

// NewID generates a collision-resistant prefixed identifier using crypto/rand.
func NewID(prefix string) string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("crypto/rand failed: %v", err))
	}
	return prefix + "_" + hex.EncodeToString(buf)
}

// CanTransitionTask validates allowed Task state-machine transitions.
func CanTransitionTask(from, to TaskStatus) bool {
	if from == to {
		return false
	}

	switch from {
	case TaskQueued:
		return to == TaskAnalyzing || to == TaskCancelled
	case TaskAnalyzing:
		return to == TaskAwaitingPlanApproval || to == TaskFailed || to == TaskCancelled
	case TaskAwaitingPlanApproval:
		return to == TaskImplementing || to == TaskAnalyzing || to == TaskRejected || to == TaskCancelled
	case TaskImplementing:
		return to == TaskVerifying || to == TaskFailed || to == TaskCancelled
	case TaskVerifying:
		return to == TaskRepairing || to == TaskReviewing || to == TaskNeedsHuman || to == TaskFailed || to == TaskCancelled
	case TaskRepairing:
		return to == TaskVerifying || to == TaskFailed || to == TaskCancelled
	case TaskReviewing:
		return to == TaskCreatingPR || to == TaskNeedsHuman || to == TaskFailed
	case TaskCreatingPR:
		return to == TaskPRCreated || to == TaskFailed
	default:
		return false
	}
}
