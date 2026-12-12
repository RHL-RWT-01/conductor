# Engineering Factory --- Project Brief

**Status:** Initial architecture and MVP definition\
**Working name:** Engineering Factory\
**Primary objective:** Build an AI-powered engineering system that
automates work on existing software repositories, from issue intake
through implementation, verification, and pull-request creation.

------------------------------------------------------------------------

## 1. Product vision

Build an engineering factory that behaves like a reliable engineering
workflow system---not merely a code-generation chatbot.

It should accept engineering work such as GitHub issues, bug reports,
and feature requests; understand the target repository; create an
implementation plan; delegate work to coding agents; execute changes in
isolated environments; verify the result; and prepare a pull request
with evidence.

### Core principle

**Agents perform engineering tasks. The factory owns orchestration,
state, execution, verification, governance, and delivery.**

The factory must remain useful even when a particular model or
coding-agent provider changes. Provider-specific details should be
hidden behind adapters.

### Initial scope

Focus on existing repositories and established engineering workflows.

In scope: - GitHub repository onboarding. - Issue and task intake. -
Repository analysis and relevant-code discovery. - Structured
implementation planning. - Coding-agent execution in isolated
workspaces. - Automated verification. - Independent review. -
Pull-request creation. - Workflow observability, retries, cancellation,
and recovery.

Out of scope for the first MVP: - Building a foundation model. -
Building a coding model or coding agent from scratch. - Autonomous
production deployments. - A general-purpose no-code app builder. - A
large collection of specialized agents. - Multi-tenant SaaS billing and
enterprise administration. - Kubernetes-based infrastructure before
there is a demonstrated need.

------------------------------------------------------------------------

## 2. Target workflow

The first end-to-end workflow is:

**GitHub Issue → Analysis → Plan → Implementation → Verification →
Review → Human Approval → Draft Pull Request**

1.  A user connects a GitHub repository.
2.  The factory inspects the repository and detects its languages,
    frameworks, structure, and available test commands.
3.  A user selects an issue or submits an engineering task.
4.  An analysis step clarifies requirements, acceptance criteria,
    constraints, and likely affected areas.
5.  A planner creates a structured implementation plan and identifies
    dependencies.
6.  The user approves the plan.
7.  The orchestrator creates an isolated execution workspace and assigns
    the task to a coding agent.
8.  The agent modifies the code, runs appropriate commands, and reports
    its work.
9.  The verification pipeline runs tests, linters, type checks, and
    configured security checks.
10. On failure, the factory may send actionable diagnostics back to the
    worker, subject to bounded retry policies.
11. An independent review step inspects the diff, requirements coverage,
    and verification evidence.
12. The factory creates a draft pull request containing a summary, test
    evidence, risks, and known limitations.
13. A human reviews and decides whether to merge.

Do not allow automatic merging or production deployment in the initial
MVP.

------------------------------------------------------------------------

## 3. High-level architecture

``` mermaid
flowchart TD
    A["GitHub Issues / PRs / Engineering Requests"] --> B["Factory API"]
    B --> C["Project & Repository Manager"]
    C --> D["Issue Analysis"]
    D --> E["Implementation Planner"]
    E --> F["Workflow Orchestrator"]
    F --> G["Task Scheduler"]
    G --> H["Agent Worker"]
    H --> I["Isolated Execution Environment"]
    I --> J["Code Changes"]
    J --> K["Verification Pipeline"]
    K -->|Failed: bounded retry| H
    K -->|Passed| L["Independent Review"]
    L --> M["Human Approval"]
    M --> N["Draft GitHub Pull Request"]
    N --> O["GitHub CI / Human Merge"]
```

### Major subsystems

  -----------------------------------------------------------------------
  Subsystem                           Responsibility
  ----------------------------------- -----------------------------------
  Control plane                       Projects, repositories, tasks,
                                      runs, approvals, configuration,
                                      audit history

  Repository intelligence             Repository inspection, symbols,
                                      dependency relationships,
                                      conventions, code search

  Planning                            Requirements, acceptance criteria,
                                      implementation plans, task
                                      dependencies

  Orchestration                       Workflow state, scheduling,
                                      retries, timeouts, cancellation,
                                      recovery

  Agent execution                     Agent adapters, tool access,
                                      execution lifecycle, structured
                                      results

  Execution isolation                 Containers, Git worktrees, resource
                                      limits, filesystem and network
                                      boundaries

  Verification                        Tests, linting, type checks,
                                      security checks, acceptance checks

  Review                              Diff review, requirements coverage,
                                      risk analysis, verification
                                      evidence

  Delivery                            Branches, commits, pull requests,
                                      CI status

  Observability                       Logs, traces, metrics, model/agent
                                      usage, run history
  -----------------------------------------------------------------------

------------------------------------------------------------------------

## 4. Existing coding-agent subscriptions

The initial environment already includes:

-   **Claude Code**
-   **Google Antigravity**

Treat these as available engineering tools, not as the factory itself.

### Initial usage hypothesis

  -----------------------------------------------------------------------
  Tool                                Potential role
  ----------------------------------- -----------------------------------
  Claude Code                         Primary implementation worker where
                                      its supported automation interface
                                      and account terms permit

  Antigravity                         Secondary engineering environment
                                      for exploration, alternative
                                      implementations, and independent
                                      inspection
  -----------------------------------------------------------------------

Important constraints:

-   A consumer subscription is not automatically equivalent to API
    access or an unrestricted headless-agent license.
-   Verify supported CLI, automation, and programmatic interfaces, as
    well as the relevant account terms, before integrating a tool into
    unattended workflows.
-   Do not assume Antigravity exposes a stable headless worker
    interface. Validate this before designing around it.
-   Keep the factory independent of any one vendor.
-   Begin with one reliable worker integration. Add another only after
    the first workflow is measurable and stable.

### Provider-neutral agent interface

The orchestrator should depend on a stable internal contract rather than
vendor-specific commands or prompts.

Illustrative Go interface:

``` go
type Agent interface {
    Execute(ctx context.Context, task Task) (Result, error)
    Inspect(ctx context.Context, task Task) (Result, error)
}
```

The actual contract will likely need additional capabilities such as: -
capability discovery; - cancellation; - streaming or event reporting; -
timeout handling; - workspace configuration; - structured status and
error types; - usage and cost metadata, when available.

Do not assume every provider supports every capability. Model
capabilities explicitly.

------------------------------------------------------------------------

## 5. Proposed technology stack

Keep the first version operationally simple. Prefer a modular monolith
and separate worker processes over premature microservices.

  -----------------------------------------------------------------------
  Layer                   Initial recommendation  Notes
  ----------------------- ----------------------- -----------------------
  Control plane/API       Go                      Strong fit for platform
                                                  services and
                                                  concurrency

  Dashboard               Next.js + TypeScript    Start with a small
                                                  operational UI

  Workflow engine         Temporal                Durable workflows,
                                                  retries, timers,
                                                  recovery

  Primary database        PostgreSQL              Projects, repositories,
                                                  tasks, runs, artifacts
                                                  metadata

  Agent worker            Python or Go            Choose based on the
                                                  agent integration and
                                                  SDK ecosystem

  Execution isolation     Docker + Git worktrees  Local-first execution
                                                  for the prototype

  Git integration         GitHub App + webhooks   Prefer scoped
                                                  installation
                                                  permissions

  Code intelligence       tree-sitter, ast-grep,  Structural and lexical
                          ripgrep                 retrieval

  Verification            Existing repository     Detect and invoke
                          test and CI tools       project-specific
                                                  commands

  Observability           OpenTelemetry +         Operational traces plus
                          Langfuse                LLM/agent-specific
                                                  traces

  Secrets                 Infisical or a cloud    Never expose broad
                          secret manager          secrets to an agent by
                                                  default
  -----------------------------------------------------------------------

### Architectural notes

-   Use Temporal as the workflow engine rather than introducing a
    separate queue immediately.
-   PostgreSQL is the source of truth for product and workflow metadata;
    Temporal owns workflow execution state.
-   Use Docker locally before adopting a managed sandbox provider.
-   Add Redis, NATS, or another messaging system only when a concrete
    requirement justifies it.
-   Avoid a separate vector database in the first version.
-   Keep provider integrations behind interfaces so that models, coding
    agents, and sandbox providers can be replaced.

------------------------------------------------------------------------

## 6. Repository intelligence strategy

Do not start by embedding every source file into a vector database.

Begin with deterministic and inexpensive techniques:

1.  Repository tree and file metadata.
2.  Language and framework detection.
3.  Build, test, lint, and type-check command discovery.
4.  Lexical search with ripgrep.
5.  AST and symbol extraction with tree-sitter or language-specific
    tooling.
6.  Structural code search with ast-grep.
7.  Dependency and import relationship analysis.
8.  Git history and ownership signals where available.

Add semantic retrieval when evaluation shows that lexical and structural
retrieval are insufficient.

The goal is not to index everything indiscriminately. The goal is to
retrieve the smallest useful context for a particular engineering task
and preserve traceability to source files and symbols.

------------------------------------------------------------------------

## 7. Execution isolation and security

An agent that can edit code and run shell commands must be treated as
untrusted workload execution.

Initial safeguards:

-   Create a dedicated Git worktree and branch per task.
-   Run commands inside an isolated container.
-   Set CPU, memory, disk, process, and execution-time limits.
-   Use a non-root container user where practical.
-   Mount only the workspace and explicitly required directories.
-   Do not mount the host home directory, SSH agent, Docker socket, or
    broad credentials into agent containers.
-   Restrict network access where practical; allow only explicitly
    required destinations.
-   Use short-lived, least-privilege GitHub credentials.
-   Keep production credentials unavailable to implementation agents.
-   Record tool invocations, commands, file changes, commits, and
    verification outcomes.
-   Support cancellation and cleanup of abandoned workspaces.
-   Require human approval before merge or production-impacting actions.

Docker is a useful MVP isolation boundary, but it is not a complete
security boundary for hostile multi-tenant workloads. Stronger isolation
may be required before exposing the system to untrusted users or
repositories.

------------------------------------------------------------------------

## 8. Verification and quality gates

A successful agent exit code does not prove that a task is correct.

The factory should evaluate changes against several independent signals:

-   Existing unit tests.
-   Integration tests where available.
-   Linting and formatting.
-   Static type checks.
-   Security and dependency scans.
-   Build success.
-   Acceptance criteria.
-   Regression tests for reported bugs.
-   Diff size and scope checks.
-   Independent review.

Verification should produce structured evidence, not only a pass/fail
string.

Example result:

``` json
{
  "status": "passed",
  "checks": [
    {
      "name": "unit-tests",
      "status": "passed",
      "summary": "All configured unit tests passed"
    },
    {
      "name": "type-check",
      "status": "passed",
      "summary": "No type errors reported"
    },
    {
      "name": "security-scan",
      "status": "not_configured",
      "summary": "No security scanner configured for this repository"
    }
  ],
  "known_limitations": []
}
```

The exact schema should be versioned and validated. Do not treat a check
that was not configured as a passing check.

Use bounded retries. For example, allow a small configurable number of
repair attempts, then stop and surface the failure for human
intervention. Avoid infinite agent/test loops.

------------------------------------------------------------------------

## 9. Development roadmap

### Stage 1 --- Repository onboarding

Deliver: - Connect a GitHub repository. - Clone or fetch it safely. -
Detect languages and frameworks. - Inspect directory structure and
project metadata. - Identify configured build, test, lint, and
type-check commands. - Run the baseline checks in an isolated
environment. - Persist repository metadata and baseline results.

**Exit criterion:** The factory can onboard a repository and reliably
report its structure and baseline health.

### Stage 2 --- Issue analysis and planning

Deliver: - Accept a GitHub issue or manually submitted task. - Extract
requirements and constraints. - Identify likely relevant files and
components. - Generate acceptance criteria. - Produce a structured
implementation plan. - Request human approval before implementation.

**Exit criterion:** A human can review and approve a machine-readable
plan before any code is changed.

### Stage 3 --- Agent execution

Deliver: - Create a task-specific Git worktree and container. - Invoke
the first supported coding-agent integration. - Track execution status,
logs, and changed files. - Enforce timeouts and cancellation. - Collect
structured results. - Preserve task-to-commit traceability.

**Exit criterion:** An approved task can produce a branch with changes
in an isolated environment.

### Stage 4 --- Verification and repair

Deliver: - Run project-specific tests and checks. - Store structured
verification evidence. - Send actionable failures to the worker. -
Implement bounded repair attempts. - Stop safely when checks remain
unsuccessful.

**Exit criterion:** The factory can distinguish verified changes from
incomplete or failing work.

### Stage 5 --- Review and pull-request creation

Deliver: - Inspect the diff independently. - Check requirements coverage
and potential regressions. - Generate a review report. - Create a draft
pull request. - Include summary, test evidence, risks, and limitations.

**Exit criterion:** A human can review a draft PR with enough evidence
to make a merge decision.

### Stage 6 --- Parallel engineering

Only after the single-task workflow is reliable: - Multiple
repositories. - Multiple concurrent tasks. - Scheduling and
prioritization. - Concurrency and resource limits. - Fairness and
backpressure. - Workflow recovery. - Per-project policies. - Usage and
cost tracking. - Better dashboards and operational controls.

------------------------------------------------------------------------

## 10. Initial MVP acceptance criteria

The first MVP is complete when all of the following work end to end:

1.  A user can connect a GitHub repository.
2.  A user can submit or select an issue.
3.  The factory produces a structured implementation plan.
4.  A user can approve or reject that plan.
5.  The factory creates an isolated workspace and branch.
6.  A supported coding agent can implement the task.
7.  The factory records the run, logs, changed files, and commits.
8.  Configured verification checks execute and produce structured
    results.
9.  Failed verification can trigger a bounded repair attempt.
10. An independent review is produced.
11. The factory can create a draft GitHub PR.
12. The workflow can be inspected, cancelled, and resumed safely where
    supported.
13. No change is merged without human approval.
14. Agent execution does not receive production secrets by default.

------------------------------------------------------------------------

## 11. Suggested initial repository layout

``` text
engineering-factory/
├── apps/
│   └── dashboard/
├── services/
│   ├── control-plane/
│   ├── orchestrator/
│   ├── agent-worker/
│   ├── repository-manager/
│   ├── execution-manager/
│   └── verification/
├── internal/
│   ├── agents/
│   ├── github/
│   ├── sandbox/
│   ├── workflows/
│   └── contracts/
├── migrations/
├── infrastructure/
├── docs/
└── docker-compose.yml
```

This is a proposed logical layout, not a requirement to create every
service immediately. Start with the smallest deployable structure that
supports the first end-to-end workflow.

------------------------------------------------------------------------

## 12. What not to build yet

Avoid spending early effort on:

-   A proprietary LLM.
-   A proprietary coding agent.
-   A custom vector database.
-   Complex agent-to-agent chat.
-   Kubernetes.
-   Autonomous production deployment.
-   Ten specialized agents.
-   A large plugin marketplace.
-   Multi-tenant billing.
-   Sophisticated dashboards before the workflow works.

The first proof of value is a reliable, auditable issue-to-draft-PR
pipeline.

------------------------------------------------------------------------

## 13. Key engineering principles

1.  **Durable workflows:** Workflow state must survive worker restarts
    and transient failures.
2.  **Structured artifacts:** Agents exchange versioned plans, task
    contracts, results, and verification evidence---not unstructured
    conversational history alone.
3.  **Provider independence:** Coding agents and model providers are
    replaceable behind explicit adapters.
4.  **Isolation by default:** Every task gets a separate workspace and
    constrained execution environment.
5.  **Verification over confidence:** Agent claims are not proof; checks
    must produce evidence.
6.  **Human control:** Require approval at meaningful risk boundaries,
    especially before merge and deployment.
7.  **Observability:** Every task should be traceable from issue to
    plan, agent run, tool activity, commit, verification, review, and
    PR.
8.  **Bounded autonomy:** Retries, time, resource use, and permissions
    must have explicit limits.
9.  **Incremental complexity:** Prove one complete workflow before
    introducing parallelism and additional infrastructure.
10. **Measure reliability:** Track task completion, verification pass
    rate, repair rate, human rework, time to PR, and cost per successful
    task.

------------------------------------------------------------------------

## 14. Initial success metrics

Capture a baseline before optimizing. Useful metrics include:

  -----------------------------------------------------------------------
  Metric                              What it tells us
  ----------------------------------- -----------------------------------
  Issue-to-draft-PR completion rate   End-to-end workflow reliability

  Verification pass rate              How often generated changes pass
                                      configured checks

  First-pass verification rate        How often changes pass without
                                      repair

  Repair attempts per task            Agent execution and planning
                                      quality

  Human rework rate                   How much work remains after the
                                      factory

  Time to draft PR                    Workflow speed

  Failed or abandoned run rate        Operational reliability

  Cost per successful task            Economic efficiency

  Revert or defect rate               Downstream quality
  -----------------------------------------------------------------------

Do not optimize for lines of code generated or number of agents. Those
are weak proxies for engineering value.

------------------------------------------------------------------------

## 15. Immediate implementation sequence

Start with this sequence:

1.  Create the repository and a concise architecture decision record.
2.  Define core domain entities: Project, Repository, Issue, Task,
    WorkflowRun, AgentRun, Workspace, Artifact, VerificationRun, Review,
    PullRequest.
3.  Define versioned contracts for plans, task assignments, agent
    results, and verification reports.
4.  Implement GitHub repository connection and repository onboarding.
5.  Implement one durable workflow for a single task.
6.  Implement isolated worktree/container creation and cleanup.
7.  Integrate one coding-agent execution path that is supported by its
    provider.
8.  Add verification and structured evidence.
9.  Add independent review and draft PR creation.
10. Add operational UI only as needed to inspect and control runs.

### First implementation target

**Connect one GitHub repository, submit one issue, and produce one
verified draft pull request without merging it.**

This is the narrowest useful demonstration that the system is an
engineering factory rather than just a coding-agent wrapper.

------------------------------------------------------------------------

## 16. Resolved MVP decisions (see ADR-001)

All initial open decisions have been resolved for the local-first MVP and documented in detail in [docs/adr/001-mvp-architecture.md](docs/adr/001-mvp-architecture.md) and [docs/domain-and-contracts.md](docs/domain-and-contracts.md):

-   **GitHub authentication:** Fine-grained GitHub PAT / `gh` CLI token first behind a `GitHubClient` interface (swap to GitHub App + webhooks later).
-   **First coding-agent interface:** Claude Code CLI (headless JSON mode) / Anthropic API (`ANTHROPIC_API_KEY`) behind the provider-neutral `Agent` interface.
-   **Runtime topology:** Local-first on the developer's machine (`docker-compose.yml` for PostgreSQL only), implemented as a Go modular monolith (`cmd/factory-api`, `cmd/factory-worker`, `cmd/factory` CLI) with a custom PostgreSQL-backed durable workflow engine (`internal/engine`) instead of Temporal; Next.js dashboard added once Stages 1–5 work end to end.
-   **Initial target stacks:** Go, Node.js / TypeScript, and Python — auto-detected from repository manifests with optional DB-stored or `.factory.yaml` overrides.
-   **Workspace & network isolation:** Host-cached bare mirror + standalone local clone per task (`git clone --no-hardlinks`) mounted into Docker (avoiding host `.git` exposure from Docker-mounted worktrees). Two-phase container lifecycle: Phase 1 (Bootstrap) installs dependencies with registry access; Phase 2 (Agent & Verify) blocks direct internet, routes agent calls through a host-side egress proxy that injects `ANTHROPIC_API_KEY`, and runs verification with `--network=none`.
-   **Artifact storage & retention:** Structured artifacts (`RepoProfile`, `ImplementationPlan`, `VerificationReport`, `ReviewReport`) in PostgreSQL `jsonb`; raw logs/diffs on local disk behind an `ArtifactStore` interface. Keep failed workspaces for 7 days; clean up completed/cancelled workspaces after 24 hours.
-   **Default guardrails:** Max 2 repair attempts, 15m agent timeout, 10m verification timeout, 2 CPU / 4 GB RAM / 256 PIDs per container, concurrency of 1 active task.
-   **Approval gates:** Explicit human approval after the implementation plan (via a durable workflow signal in `internal/engine`) and before merging on GitHub. Draft PRs open automatically once verification and fresh read-only independent review pass.
