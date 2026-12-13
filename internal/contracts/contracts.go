package contracts

import (
	"errors"
	"fmt"
	"time"
)

const (
	SchemaRepoProfileV1        = "repo_profile/v1"
	SchemaImplementationPlanV1 = "implementation_plan/v1"
	SchemaTaskAssignmentV1     = "task_assignment/v1"
	SchemaAgentResultV1        = "agent_result/v1"
	SchemaVerificationReportV1 = "verification_report/v1"
	SchemaReviewReportV1       = "review_report/v1"
)

type CheckStatus string

const (
	CheckStatusPassed        CheckStatus = "passed"
	CheckStatusFailed        CheckStatus = "failed"
	CheckStatusNotConfigured CheckStatus = "not_configured"
	CheckStatusError         CheckStatus = "error"
)

type VerificationStatus string

const (
	VerificationStatusPassed VerificationStatus = "passed"
	VerificationStatusFailed VerificationStatus = "failed"
	VerificationStatusError  VerificationStatus = "error"
)

type LanguageInfo struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
	Source  string `json:"source,omitempty"`
	Primary bool   `json:"primary"`
}

type CheckSpec struct {
	Kind       string `json:"kind"`
	Command    string `json:"command"`
	Source     string `json:"source,omitempty"`
	Configured bool   `json:"configured"`
}

// RepoProfile is the versioned v1 output of deterministic repository inspection.
type RepoProfile struct {
	SchemaVersion         string         `json:"schema_version"`
	DefaultBranch         string         `json:"default_branch"`
	HeadSHA               string         `json:"head_sha"`
	Languages             []LanguageInfo `json:"languages"`
	PackageManagers       []string       `json:"package_managers"`
	Frameworks            []string       `json:"frameworks"`
	SuggestedSandboxImage string         `json:"suggested_sandbox_image"`
	BootstrapCommands     []string       `json:"bootstrap_commands"`
	Checks                []CheckSpec    `json:"checks"`
	TopLevelDirs          []string       `json:"top_level_dirs"`
	DetectedAt            time.Time      `json:"detected_at"`
}

func (p RepoProfile) Validate() error {
	if p.SchemaVersion != SchemaRepoProfileV1 {
		return fmt.Errorf("invalid repo_profile schema_version %q", p.SchemaVersion)
	}
	if p.SuggestedSandboxImage == "" {
		return errors.New("suggested_sandbox_image is required")
	}
	for i, c := range p.Checks {
		if c.Kind == "" {
			return fmt.Errorf("checks[%d].kind is required", i)
		}
		if c.Configured && c.Command == "" {
			return fmt.Errorf("checks[%d] (%s) is configured but has empty command", i, c.Kind)
		}
	}
	return nil
}

type AffectedFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type PlanStep struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Details   string   `json:"details"`
	DependsOn []string `json:"depends_on"`
}

// ImplementationPlan is the versioned v1 structured plan awaiting human approval.
type ImplementationPlan struct {
	SchemaVersion      string         `json:"schema_version"`
	TaskID             string         `json:"task_id"`
	Summary            string         `json:"summary"`
	Requirements       []string       `json:"requirements"`
	AcceptanceCriteria []string       `json:"acceptance_criteria"`
	AffectedFiles      []AffectedFile `json:"affected_files"`
	Steps              []PlanStep     `json:"steps"`
	VerificationPlan   []string       `json:"verification_plan"`
	Risks              []string       `json:"risks"`
	OutOfScope         []string       `json:"out_of_scope"`
}

func (p ImplementationPlan) Validate() error {
	if p.SchemaVersion != SchemaImplementationPlanV1 {
		return fmt.Errorf("invalid implementation_plan schema_version %q", p.SchemaVersion)
	}
	if p.TaskID == "" {
		return errors.New("task_id is required")
	}
	if p.Summary == "" {
		return errors.New("summary is required")
	}
	if len(p.Steps) == 0 {
		return errors.New("at least one implementation step is required")
	}
	return nil
}

type TaskConstraints struct {
	TimeoutSeconds         int     `json:"timeout_seconds"`
	AllowGitPush           bool    `json:"allow_git_push"`
	AllowDependencyChanges bool    `json:"allow_dependency_changes"`
	MaxTurns               int     `json:"max_turns,omitempty"`
	MaxBudgetUSD           float64 `json:"max_budget_usd,omitempty"`
}

type RepairContext struct {
	PreviousReport VerificationReport `json:"previous_report"`
	FailureSummary string             `json:"failure_summary"`
}

// TaskAssignment is the versioned v1 input handed to an Agent worker.
type TaskAssignment struct {
	SchemaVersion    string                           `json:"schema_version"`
	TaskID           string                           `json:"task_id"`
	WorkflowRunID    string                           `json:"workflow_run_id"`
	Mode             string                           `json:"mode"` // "implement" | "repair" | "inspect"
	Attempt          int                              `json:"attempt"`
	WorkspacePath    string                           `json:"workspace_path"`
	BaseSHA          string                           `json:"base_sha"`
	BranchName       string                           `json:"branch_name"`
	ProviderOverride string                           `json:"provider_override,omitempty"`
	ModelOverride    string                           `json:"model_override,omitempty"`
	PromptOverride   string                           `json:"prompt_override,omitempty"`
	RepoInstructions string                           `json:"repo_instructions,omitempty"`
	ResumeSessionID  string                           `json:"resume_session_id,omitempty"`
	Plan             ImplementationPlan               `json:"plan"`
	RepairContext    *RepairContext                   `json:"repair_context,omitempty"`
	Constraints      TaskConstraints                  `json:"constraints"`
	LogSink          func(stream, level, line string) `json:"-"`
}

func (a TaskAssignment) Validate() error {
	if a.SchemaVersion != SchemaTaskAssignmentV1 {
		return fmt.Errorf("invalid task_assignment schema_version %q", a.SchemaVersion)
	}
	if a.TaskID == "" || a.WorkflowRunID == "" {
		return errors.New("task_id and workflow_run_id are required")
	}
	switch a.Mode {
	case "implement", "repair", "inspect":
	default:
		return fmt.Errorf("unsupported task assignment mode %q", a.Mode)
	}
	if a.Attempt < 1 {
		return errors.New("attempt must be >= 1")
	}
	return nil
}

type AgentUsage struct {
	InputTokens      int64   `json:"input_tokens"`
	OutputTokens     int64   `json:"output_tokens"`
	EstimatedCostUSD float64 `json:"estimated_cost_usd"`
	DurationMS       int64   `json:"duration_ms"`
}

// AgentResult is the versioned v1 structured output returned by any Agent adapter.
type AgentResult struct {
	SchemaVersion string     `json:"schema_version"`
	Provider      string     `json:"provider"`
	Model         string     `json:"model"`
	SessionID     string     `json:"session_id,omitempty"`
	Status        string     `json:"status"` // "completed" | "failed" | "timed_out" | "cancelled"
	Summary       string     `json:"summary"`
	ChangedFiles  []string   `json:"changed_files"`
	Commits       []string   `json:"commits"`
	Usage         AgentUsage `json:"usage"`
	RawLogURI     string     `json:"raw_log_uri"`
	Error         string     `json:"error,omitempty"`
}

func (r AgentResult) Validate() error {
	if r.SchemaVersion != SchemaAgentResultV1 {
		return fmt.Errorf("invalid agent_result schema_version %q", r.SchemaVersion)
	}
	if r.Provider == "" {
		return errors.New("provider is required")
	}
	switch r.Status {
	case "completed", "failed", "timed_out", "cancelled":
	default:
		return fmt.Errorf("invalid agent status %q", r.Status)
	}
	return nil
}

type CheckResult struct {
	Kind       string      `json:"kind"`
	Command    string      `json:"command"`
	Status     CheckStatus `json:"status"`
	ExitCode   *int        `json:"exit_code"`
	DurationMS int64       `json:"duration_ms"`
	Summary    string      `json:"summary"`
	LogURI     string      `json:"log_uri"`
}

type DiffStats struct {
	FilesChanged int `json:"files_changed"`
	Insertions   int `json:"insertions"`
	Deletions    int `json:"deletions"`
}

// VerificationReport is the versioned v1 structured output of verification checks.
type VerificationReport struct {
	SchemaVersion    string             `json:"schema_version"`
	Status           VerificationStatus `json:"status"`
	HeadSHA          string             `json:"head_sha"`
	DurationMS       int64              `json:"duration_ms"`
	Checks           []CheckResult      `json:"checks"`
	DiffStats        *DiffStats         `json:"diff_stats,omitempty"`
	KnownLimitations []string           `json:"known_limitations"`
}

func (r VerificationReport) Validate() error {
	if r.SchemaVersion != SchemaVerificationReportV1 {
		return fmt.Errorf("invalid verification_report schema_version %q", r.SchemaVersion)
	}
	switch r.Status {
	case VerificationStatusPassed, VerificationStatusFailed, VerificationStatusError:
	default:
		return fmt.Errorf("invalid verification status %q", r.Status)
	}
	for i, c := range r.Checks {
		if c.Kind == "" {
			return fmt.Errorf("checks[%d].kind is required", i)
		}
		switch c.Status {
		case CheckStatusPassed, CheckStatusFailed, CheckStatusNotConfigured, CheckStatusError:
		default:
			return fmt.Errorf("checks[%d] has invalid status %q", i, c.Status)
		}
	}
	return nil
}

type RequirementCoverage struct {
	Requirement string `json:"requirement"`
	Status      string `json:"status"` // "met" | "partial" | "missing"
	Evidence    string `json:"evidence"`
}

type ReviewFinding struct {
	Severity string `json:"severity"` // "high" | "medium" | "low"
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Message  string `json:"message"`
}

// ReviewReport is the versioned v1 output of independent diff review.
type ReviewReport struct {
	SchemaVersion        string                `json:"schema_version"`
	Verdict              string                `json:"verdict"` // "approve" | "approve_with_notes" | "block"
	Summary              string                `json:"summary"`
	RequirementsCoverage []RequirementCoverage `json:"requirements_coverage"`
	Findings             []ReviewFinding       `json:"findings"`
	Risks                []string              `json:"risks"`
	RecommendedPRTitle   string                `json:"recommended_pr_title"`
}

func (r ReviewReport) Validate() error {
	if r.SchemaVersion != SchemaReviewReportV1 {
		return fmt.Errorf("invalid review_report schema_version %q", r.SchemaVersion)
	}
	switch r.Verdict {
	case "approve", "approve_with_notes", "block":
	default:
		return fmt.Errorf("invalid review verdict %q", r.Verdict)
	}
	if r.Summary == "" {
		return errors.New("summary is required")
	}
	return nil
}
