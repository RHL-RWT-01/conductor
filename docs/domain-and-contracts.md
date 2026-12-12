# Domain Model, Core Interfaces, and Versioned Contracts (`v1`)

This document defines the canonical domain entities, PostgreSQL storage boundaries, Go provider interfaces, and versioned JSON contracts (`v1`) for Engineering Factory.

---

## 1. Core Domain Entities & Lifecycle

### Entity Overview

1. **Project** — Logical grouping of one or more repositories and default factory policies.
2. **Repository** — A connected GitHub repository (`owner/name`), default branch, cached mirror path, detected `RepoProfile` (`v1`), optional policy/command overrides, and latest baseline verification status.
3. **Issue** — An imported GitHub issue (or manually submitted task description) tied to a Repository.
4. **Task** — A unit of engineering work targeting an Issue, tracking its high-level status from intake to Draft PR.
5. **WorkflowRun** — A single Temporal workflow execution (`temporal_workflow_id`, `temporal_run_id`) executing a Task.
6. **Workspace** — An isolated standalone local clone and branch (`factory/<slug>`) created for a WorkflowRun, with lifecycle status (`creating`, `ready`, `in_use`, `cleaned`, `failed`).
7. **AgentRun** — A single invocation of a coding or inspection agent (phase: `analyze_plan`, `implement`, `repair`, `review`), storing provider, model, token/cost metadata, exit status, and log artifact pointer.
8. **VerificationRun** — One execution of configured checks (baseline or post-implementation), storing the structured `VerificationReport` (`v1`) and log artifact pointers.
9. **Review** — An independent review of a diff and verification evidence, storing the structured `ReviewReport` (`v1`).
10. **PullRequest** — A created GitHub Draft PR (`pr_number`, `url`, `head_branch`, `base_branch`, `head_sha`, `state`).
11. **Artifact** — Pointer to persisted blobs/documents (`kind`, `schema_version`, `content_json` in Postgres for structured artifacts, or `storage_uri` in `ArtifactStore` for raw logs/diffs).

### Task State Machine

```mermaid
stateDiagram-v2
    [*] --> queued
    queued --> analyzing
    analyzing --> awaiting_plan_approval
    awaiting_plan_approval --> implementing: approved
    awaiting_plan_approval --> rejected: rejected
    implementing --> verifying
    verifying --> repairing: failed (attempt <= max_repairs)
    repairing --> verifying
    verifying --> needs_human: failed (attempts exhausted)
    verifying --> reviewing: passed
    reviewing --> creating_pr: approved / passed_with_notes
    reviewing --> needs_human: blocked_by_review
    creating_pr --> pr_created
    analyzing --> failed
    implementing --> failed
    repairing --> failed
    verifying --> failed
    reviewing --> failed
    creating_pr --> failed
    queued --> cancelled
    analyzing --> cancelled
    awaiting_plan_approval --> cancelled
    implementing --> cancelled
    verifying --> cancelled
    repairing --> cancelled
```

### Idempotency Rule
Every write from a Temporal activity includes `idempotency_key = "<workflow_run_id>:<step>:<attempt>"` with a unique constraint in PostgreSQL so retried activities update/return the existing record instead of creating duplicates.

---

## 2. Provider-Neutral Go Interfaces

```go
package contracts

import "context"

// Agent executes coding or read-only inspection work inside a prepared sandbox.
type Agent interface {
    Name() string
    Capabilities() AgentCapabilities
    Inspect(ctx context.Context, req AgentRequest) (AgentResult, error)
    Execute(ctx context.Context, req AgentRequest) (AgentResult, error)
}

type AgentCapabilities struct {
    SupportsReadOnlyMode bool
    SupportsJSONStream   bool
    SupportsCostMetadata bool
    SupportsCancellation bool
}

// GitHubClient isolates authentication (PAT/gh in MVP, GitHub App later).
type GitHubClient interface {
    GetRepository(ctx context.Context, owner, name string) (GitHubRepo, error)
    GetIssue(ctx context.Context, owner, name string, number int) (GitHubIssue, error)
    ListIssues(ctx context.Context, owner, name string, filter IssueFilter) ([]GitHubIssue, error)
    CreateDraftPullRequest(ctx context.Context, req CreatePRRequest) (GitHubPR, error)
    GetCloneToken(ctx context.Context, owner, name string) (string, error)
}

// SandboxRunner manages isolated container execution for bootstrap, agent, and verify phases.
type SandboxRunner interface {
    Bootstrap(ctx context.Context, cfg SandboxConfig, commands []string) (ExecOutput, error)
    RunCommand(ctx context.Context, cfg SandboxConfig, cmd CommandSpec) (ExecOutput, error)
}

// ArtifactStore stores large unstructured blobs (raw logs, diffs).
type ArtifactStore interface {
    Put(ctx context.Context, key string, data []byte, contentType string) (uri string, err error)
    Get(ctx context.Context, uri string) ([]byte, error)
    Delete(ctx context.Context, uri string) error
}
```

---

## 3. Versioned JSON Contracts (`v1`)

Every structured artifact includes a top-level `schema_version` field and is validated before persistence or handoff between workflow steps.

### 3.1 `RepoProfile` (`repo_profile/v1`)
Produced during **Stage 1 — Repository Onboarding**.

```json
{
  "schema_version": "repo_profile/v1",
  "default_branch": "main",
  "head_sha": "abc123def456",
  "languages": [
    { "name": "go", "version": "1.23", "source": "go.mod", "primary": true }
  ],
  "package_managers": ["go-modules"],
  "frameworks": ["net/http"],
  "suggested_sandbox_image": "factory-sandbox-go:1.23",
  "bootstrap_commands": [
    "go mod download"
  ],
  "checks": [
    { "kind": "unit-tests", "command": "go test ./...", "source": "go.mod", "configured": true },
    { "kind": "vet", "command": "go vet ./...", "source": "go.mod", "configured": true },
    { "kind": "lint", "command": "", "source": "", "configured": false },
    { "kind": "build", "command": "go build ./...", "source": "go.mod", "configured": true }
  ],
  "top_level_dirs": ["cmd", "internal", "migrations", "docs"],
  "detected_at": "2026-12-11T12:30:00Z"
}
```

### 3.2 `ImplementationPlan` (`implementation_plan/v1`)
Produced during **Stage 2 — Issue Analysis & Planning** and presented for human approval.

```json
{
  "schema_version": "implementation_plan/v1",
  "task_id": "task_01J...",
  "summary": "Add exponential backoff retry for transient GitHub 5xx responses",
  "requirements": [
    "Retry HTTP 502, 503, and 504 responses up to 3 times with jittered backoff",
    "Do not retry HTTP 4xx client errors except 429 with Retry-After"
  ],
  "acceptance_criteria": [
    "Unit tests verify 503 retries succeed on 3rd attempt",
    "Unit tests verify 404 fails immediately without retry",
    "Existing GitHub client tests pass"
  ],
  "affected_files": [
    { "path": "internal/github/client.go", "reason": "Add retry transport wrapper" },
    { "path": "internal/github/client_test.go", "reason": "Add retry unit tests" }
  ],
  "steps": [
    {
      "id": "step-1",
      "title": "Implement bounded retry transport",
      "details": "Wrap http.RoundTripper with context-aware backoff and Retry-After support.",
      "depends_on": []
    },
    {
      "id": "step-2",
      "title": "Add table-driven tests",
      "details": "Cover 5xx recovery, 4xx fast-fail, 429 Retry-After, and context cancellation.",
      "depends_on": ["step-1"]
    }
  ],
  "verification_plan": ["unit-tests", "vet", "build"],
  "risks": [
    "Non-idempotent POST requests must only retry when request body is replayable"
  ],
  "out_of_scope": [
    "Changing GitHub authentication flow"
  ]
}
```

### 3.3 `TaskAssignment` (`task_assignment/v1`)
Input handed to `Agent.Execute` during **Stage 3 (Implementation)** and **Stage 4 (Repair)**.

```json
{
  "schema_version": "task_assignment/v1",
  "task_id": "task_01J...",
  "workflow_run_id": "wfr_01J...",
  "mode": "implement",
  "attempt": 1,
  "workspace_path": "/workspace",
  "base_sha": "abc123def456",
  "branch_name": "factory/gh-42-github-retries",
  "plan": {},
  "repair_context": null,
  "constraints": {
    "timeout_seconds": 900,
    "allow_git_push": false,
    "allow_dependency_changes": false
  }
}
```

*(When `mode == "repair"`, `repair_context` contains the previous failing `VerificationReport` and relevant truncated stderr/stdout excerpts.)*

### 3.4 `AgentResult` (`agent_result/v1`)
Structured output returned by any `Agent` adapter.

```json
{
  "schema_version": "agent_result/v1",
  "provider": "claude-code",
  "model": "claude-sonnet-4-...",
  "status": "completed",
  "summary": "Implemented retry transport and added 6 unit test cases.",
  "changed_files": [
    "internal/github/client.go",
    "internal/github/client_test.go"
  ],
  "commits": ["9f8e7d6c5b4a"],
  "usage": {
    "input_tokens": 18420,
    "output_tokens": 3110,
    "estimated_cost_usd": 0.102,
    "duration_ms": 48210
  },
  "raw_log_uri": "file://data/artifacts/wfr_01J.../agent-attempt-1.jsonl",
  "error": null
}
```

### 3.5 `VerificationReport` (`verification_report/v1`)
Produced during **Stage 1 (Baseline)** and **Stage 4 (Verification)**. Never marks `not_configured` as `passed`.

```json
{
  "schema_version": "verification_report/v1",
  "status": "passed",
  "head_sha": "9f8e7d6c5b4a",
  "duration_ms": 14320,
  "checks": [
    {
      "kind": "unit-tests",
      "command": "go test ./...",
      "status": "passed",
      "exit_code": 0,
      "duration_ms": 9800,
      "summary": "All packages passed",
      "log_uri": "file://data/artifacts/wfr_01J.../verify-1-unit-tests.log"
    },
    {
      "kind": "lint",
      "command": "",
      "status": "not_configured",
      "exit_code": null,
      "duration_ms": 0,
      "summary": "No linter detected or configured for this repository",
      "log_uri": ""
    }
  ],
  "diff_stats": {
    "files_changed": 2,
    "insertions": 114,
    "deletions": 8
  },
  "known_limitations": [
    "No security scanner configured for this repository"
  ]
}
```

### 3.6 `ReviewReport` (`review_report/v1`)
Produced during **Stage 5 (Independent Review)** in a fresh read-only context.

```json
{
  "schema_version": "review_report/v1",
  "verdict": "approve",
  "summary": "Changes match the approved plan and all configured checks pass.",
  "requirements_coverage": [
    {
      "requirement": "Retry HTTP 502, 503, and 504 responses up to 3 times",
      "status": "met",
      "evidence": "internal/github/client.go:42-88 and TestRetryOn503"
    }
  ],
  "findings": [
    {
      "severity": "low",
      "file": "internal/github/client.go",
      "line": 71,
      "message": "Consider capping Retry-After duration to avoid long hangs."
    }
  ],
  "risks": [],
  "recommended_pr_title": "Add bounded retry handling for transient GitHub 5xx errors"
}
```
