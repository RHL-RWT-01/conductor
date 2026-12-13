package domain

import "time"

type AutonomyMode string

const (
	AutonomyRequirePlanApproval AutonomyMode = "require_plan_approval"
	AutonomyAutoDraftPR         AutonomyMode = "auto_draft_pr"
)

type TriggerSource string

const (
	TriggerSourceGitHub   TriggerSource = "github"
	TriggerSourceSentry   TriggerSource = "sentry"
	TriggerSourceLinear   TriggerSource = "linear"
	TriggerSourceJira     TriggerSource = "jira"
	TriggerSourceCustom   TriggerSource = "custom"
	TriggerSourceSchedule TriggerSource = "schedule"
)

type TriggerEventStatus string

const (
	TriggerEventAccepted         TriggerEventStatus = "accepted"
	TriggerEventDeduplicated     TriggerEventStatus = "deduplicated"
	TriggerEventIgnored          TriggerEventStatus = "ignored"
	TriggerEventBlockedBudget    TriggerEventStatus = "blocked_budget"
	TriggerEventBlockedRecursion TriggerEventStatus = "blocked_recursion"
	TriggerEventError            TriggerEventStatus = "error"
)

// TriggerFilter configures source-specific matching, field extraction, or cron cadence.
type TriggerFilter struct {
	// GitHub filters
	Events        []string `json:"events,omitempty"`         // e.g. ["issues.labeled", "issue_comment", "workflow_run.failed"]
	Labels        []string `json:"labels,omitempty"`         // e.g. ["factory:auto", "bug"]
	CommandPrefix string   `json:"command_prefix,omitempty"` // e.g. "/factory"
	Branches      []string `json:"branches,omitempty"`       // e.g. ["main"]

	// Custom webhook JSON dot-path extraction
	TitlePath          string `json:"title_path,omitempty"`
	DescriptionPath    string `json:"description_path,omitempty"`
	DedupeKeyPath      string `json:"dedupe_key_path,omitempty"`
	RecursionDepthPath string `json:"recursion_depth_path,omitempty"`

	// Schedule / recurring trigger configuration
	IntervalMinutes   int    `json:"interval_minutes,omitempty"`
	PromptTitle       string `json:"prompt_title,omitempty"`
	PromptDescription string `json:"prompt_description,omitempty"`
}

// TriggerRule defines how external webhooks or schedules automatically create tasks.
type TriggerRule struct {
	ID                string        `json:"id"`
	RepositoryID      string        `json:"repository_id"`
	Name              string        `json:"name"`
	Source            TriggerSource `json:"source"`
	Enabled           bool          `json:"enabled"`
	WebhookSecret     string        `json:"webhook_secret,omitempty"`
	AutonomyMode      AutonomyMode  `json:"autonomy_mode"`
	Filter            TriggerFilter `json:"filter"`
	CooldownSeconds   int           `json:"cooldown_seconds"`
	MaxRecursionDepth int           `json:"max_recursion_depth"`
	Priority          int           `json:"priority"`
	LastTriggeredAt   *time.Time    `json:"last_triggered_at,omitempty"`
	CreatedAt         time.Time     `json:"created_at"`
	UpdatedAt         time.Time     `json:"updated_at"`
}

// TriggerEvent records every inbound webhook or scheduled evaluation for audit & deduplication.
type TriggerEvent struct {
	ID            string             `json:"id"`
	TriggerRuleID string             `json:"trigger_rule_id,omitempty"`
	RepositoryID  string             `json:"repository_id,omitempty"`
	Source        TriggerSource      `json:"source"`
	EventType     string             `json:"event_type"`
	DedupeKey     string             `json:"dedupe_key,omitempty"`
	Status        TriggerEventStatus `json:"status"`
	TaskID        string             `json:"task_id,omitempty"`
	Reason        string             `json:"reason,omitempty"`
	PayloadJSON   []byte             `json:"payload_json,omitempty"`
	CreatedAt     time.Time          `json:"created_at"`
}

// BudgetStatus exposes current daily spend against the configured autonomous safety cap.
type BudgetStatus struct {
	DailySpendUSD     float64 `json:"daily_spend_usd"`
	DailyBudgetCapUSD float64 `json:"daily_budget_cap_usd"`
	BudgetExceeded    bool    `json:"budget_exceeded"`
}
