package contracts

import (
	"context"
	"time"
)

// AgentCapabilities explicitly models what a coding-agent adapter supports.
type AgentCapabilities struct {
	SupportsReadOnlyMode bool
	SupportsJSONStream   bool
	SupportsCostMetadata bool
	SupportsCancellation bool
}

// Agent executes coding or read-only inspection work inside a prepared sandbox.
type Agent interface {
	Name() string
	Capabilities() AgentCapabilities
	Inspect(ctx context.Context, assignment TaskAssignment) (AgentResult, error)
	Execute(ctx context.Context, assignment TaskAssignment) (AgentResult, error)
}

type GitHubRepo struct {
	Owner         string
	Name          string
	FullName      string
	CloneURL      string
	DefaultBranch string
	Private       bool
	HTMLURL       string
}

type GitHubIssue struct {
	Number int
	Title  string
	Body   string
	State  string
	URL    string
	Labels []string
}

type IssueFilter struct {
	State string
	Limit int
}

type CreatePRRequest struct {
	Owner string
	Repo  string
	Title string
	Body  string
	Head  string
	Base  string
}

type GitHubPR struct {
	Number  int
	URL     string
	State   string
	Draft   bool
	HeadSHA string
}

type CheckRunRequest struct {
	Owner      string
	Repo       string
	Name       string
	HeadSHA    string
	Status     string // "queued" | "in_progress" | "completed"
	Conclusion string // "success" | "failure" | "neutral" | "action_required"
	Title      string
	Summary    string
	Text       string
}

type GitHubCheckRun struct {
	ID      int64
	HTMLURL string
	Status  string
}

// GitHubClient isolates authentication (GitHub App installation tokens, fine-grained PAT, or gh CLI).
type GitHubClient interface {
	GetRepository(ctx context.Context, owner, name string) (GitHubRepo, error)
	GetIssue(ctx context.Context, owner, name string, number int) (GitHubIssue, error)
	ListIssues(ctx context.Context, owner, name string, filter IssueFilter) ([]GitHubIssue, error)
	CreateDraftPullRequest(ctx context.Context, req CreatePRRequest) (GitHubPR, error)
	CreateIssueComment(ctx context.Context, owner, name string, number int, body string) error
	CreateCheckRun(ctx context.Context, req CheckRunRequest) (GitHubCheckRun, error)
	GetCloneToken(ctx context.Context, owner, name string) (string, error)
}

type ResourceLimits struct {
	CPUs      float64
	Memory    string // e.g. "4g"
	PIDsLimit int64
}

type SandboxConfig struct {
	Image         string
	WorkspaceDir  string
	ReadOnlyMount bool
	NetworkMode   string // "" or "bridge" for Phase 1 bootstrap; "none" for Phase 2 verify
	Env           map[string]string
	ExtraMounts   []string // optional additional bind mounts ("hostPath:containerPath[:ro]")
	Limits        ResourceLimits
	Timeout       time.Duration
	LogSink       func(stream, level, line string)
}

type CommandSpec struct {
	Name    string
	Command string
	WorkDir string
}

type ExecOutput struct {
	ExitCode   int
	Stdout     string
	Stderr     string
	DurationMS int64
	TimedOut   bool
}

// SandboxRunner manages isolated container execution for bootstrap, agent, and verify phases.
type SandboxRunner interface {
	Bootstrap(ctx context.Context, cfg SandboxConfig, commands []string) (ExecOutput, error)
	RunCommand(ctx context.Context, cfg SandboxConfig, cmd CommandSpec) (ExecOutput, error)
}

// ArtifactStore stores large unstructured blobs (raw logs, diffs) outside PostgreSQL.
type ArtifactStore interface {
	Put(ctx context.Context, key string, data []byte, contentType string) (string, error)
	Get(ctx context.Context, uri string) ([]byte, error)
	Delete(ctx context.Context, uri string) error
}
