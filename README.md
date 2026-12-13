<div align="center">

<h1>Conductor</h1>

[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)](go.mod)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-16-4169E1?logo=postgresql&logoColor=white)](docker-compose.yml)
[![Docker](https://img.shields.io/badge/Sandbox-Docker-2496ED?logo=docker&logoColor=white)](sandbox-images)
[![CI](https://img.shields.io/badge/CI-GitHub%20Actions-141413?logo=githubactions&logoColor=white)](.github/workflows/ci.yml)
[![Status](https://img.shields.io/badge/Status-Conductor%20v3-141413)](#roadmap)

<p><strong>An autonomous AI software engineering control plane for existing repositories—from GitHub issue, webhook, or scheduled intake through structured planning, isolated Docker implementation, offline verification, independent review, and Draft PR delivery.</strong></p>

<img src="docs/assets/conductor-dashboard.png" alt="Conductor Control Plane Dashboard — Operations & Telemetry" width="100%" />

</div>

> **Core principle:** Agents execute engineering tasks. Conductor owns orchestration, durable state, execution isolation, verification, governance, and delivery.

---

## Table of Contents

- [Why Engineering Factory?](#why-engineering-factory)
- [Where It Really Helps](#where-it-really-helps)
- [Architecture & How It Works](#architecture--how-it-works)
- [Core Subsystems](#core-subsystems)
- [Repository Layout](#repository-layout)
- [Quickstart](#quickstart)
- [Cloud Deployment & 24/7 Autonomous Triggers](#cloud-deployment--247-autonomous-triggers)
- [Customizing Detection (`.factory.yaml`)](#customizing-detection-factoryyaml)
- [HTTP API Reference](#http-api-reference)
- [Configuration](#configuration)
- [Roadmap](#roadmap)
- [Design Documents](#design-documents)

---

## Why Engineering Factory?

Interactive coding agents are great at editing files, but wrapping an LLM prompt in a script is not an engineering workflow:

| Problem with Ad-Hoc Coding Agents | How Engineering Factory Solves It |
|---|---|
| Runs lose progress if a laptop sleeps or a worker crashes | **Durable PostgreSQL workflow engine** checkpoints every completed step and resumes cleanly on restart |
| "It exited 0, ship it" hides skipped tests and unconfigured checks | **Structured `verification_report/v1` evidence** runs real project checks offline and explicitly reports `not_configured` instead of `passed` |
| Agent shells see your host `~/.ssh`, Docker socket, and API keys | **Isolated standalone clones + two-phase hardened Docker sandboxes** (`--cap-drop=ALL`, non-root, `--network=none` verification, host-side API egress proxy) |
| Locked into one coding agent or model vendor | **Provider-neutral Go interfaces** (`Agent`, `GitHubClient`, `SandboxRunner`, `ArtifactStore`) keep providers swappable |
| Unbounded retry loops and surprise PR merges | **Explicit guardrails** (max 2 repair attempts, hard timeouts, human approval after planning, Draft PRs only—never auto-merged) |

---

## Where It Really Helps

Engineering Factory is built for **established codebases with real CI, tests, and review standards**:

- **Backlog & bugfix throughput:** Turn well-scoped GitHub issues into verified Draft PRs with test evidence, diff summaries, and known limitations while you focus on higher-leverage design work.
- **Reliable repository onboarding & health baselines:** Automatically detect languages (Go, Node.js/TypeScript, Python), package managers, and test/lint/type-check/build commands, then verify baseline health inside an isolated container before touching a single line of code.
- **Human-in-the-loop governance:** Review and approve a machine-readable `implementation_plan/v1` before any code is modified, and inspect a fresh read-only review + structured verification report before merging.
- **Full traceability:** Every change is traceable from GitHub issue → plan → workflow step history → workspace & commit → verification logs → independent review → Draft PR.

**Non-goals for MVP:** autonomous merging/production deploys, building a proprietary LLM or coding agent, custom vector databases, multi-agent chat swarms, or Kubernetes before a single-task pipeline is proven reliable.

---

## Architecture & How It Works

The factory runs as a **Go modular monolith** with a single local infrastructure dependency (**PostgreSQL 16**) plus **Docker** for isolated execution.

```mermaid
flowchart TD
    User["Developer (CLI / HTTP API)"] --> API["cmd/factory-api\nControl Plane & REST API"]
    GH["GitHub Issues & Repos"] --> API
    API --> PG[("PostgreSQL 16\nDomain State + Durable Workflow Engine\n(workflow_runs, workflow_steps, workflow_signals)")]

    PG <-->|"FOR UPDATE SKIP LOCKED\nlease + heartbeat + replay"| Worker["cmd/factory-worker\nWorkflow Worker"]

    Worker --> RepoMgr["internal/repo\nBare Mirrors, Standalone Clones,\nGo/Node/Python Detector"]
    Worker --> Sandbox["internal/sandbox & internal/verify\nTwo-Phase Docker Execution"]

    subgraph Isolation["Isolated Task Sandbox"]
        P1["Phase 1: Bootstrap\n(bridge network -> /factory-cache)"] --> P2["Phase 2: Agent & Verification\n(host egress proxy / --network=none)"]
    end

    Sandbox --> Isolation
    Isolation --> Artifacts["internal/artifacts\nRaw Logs & Diffs (Local / S3-ready)"]
    Isolation -->|"Verification failed\n(bounded <= 2 repairs)"| Worker
    Isolation -->|"Passed -> Fresh Read-Only Review"| DraftPR["Draft GitHub Pull Request\n(Human Review & Merge)"]
```

### Target End-to-End Pipeline

```text
GitHub Issue -> Analysis & Plan -> Human Plan Approval -> Isolated Implementation
             -> Offline Verification (bounded repair) -> Independent Read-Only Review
             -> Draft Pull Request -> Human Merge
```

---

## Core Subsystems

### 1. Custom PostgreSQL-Backed Durable Workflow Engine (`internal/engine`)
Instead of introducing an external workflow cluster or message broker, durability lives directly in PostgreSQL:

- **Crash-safe worker leasing:** Workers claim ready runs (`status = 'pending' AND next_run_at <= NOW()`) or expired leases using `FOR UPDATE SKIP LOCKED`. A background heartbeat extends `lease_expires_at` and immediately cancels the active `context.Context` when cancellation is requested.
- **Step-level checkpoint replay:** Workflows wrap side effects in generic `engine.Step[T](ctx, rc, "step_name", fn)`. Completed step outputs persist as JSON in `workflow_steps`; on retry, crash recovery, or signal resume, finished steps replay from cache without re-executing.
- **Zero-cost human-approval pauses:** `engine.AwaitSignal[T](ctx, rc, "plan_decision")` transitions a run to `waiting_signal` and releases the worker immediately (holding zero goroutines or memory). Sending a signal wakes the run back to `pending` right where it left off.

### 2. Standalone Workspace Clones & Two-Phase Docker Isolation (`internal/repo`, `internal/sandbox`)
- **No host-linked Git worktrees in Docker:** Mounting a host Git worktree into a container either breaks `git` (broken host `.gitdir` pointer) or forces exposing the host `.git` directory. Instead, `internal/repo` maintains host-only bare mirrors and checks out a **standalone local clone** (`git clone --no-hardlinks`, remote stripped) per run, mounting *only* that workspace at `/workspace`.
- **Two-phase container lifecycle:**
  - **Phase 1 (Bootstrap):** Factory-controlled dependency install (`go mod download`, `npm ci`/`pnpm install`, `uv sync`/`pip install`) runs with bridge networking and writes caches to a per-workspace `/factory-cache` mount.
  - **Phase 2 (Verify / Execute):** Containers run non-root with `--cap-drop=ALL`, `--security-opt=no-new-privileges`, and CPU/RAM/PID caps (`2 vCPU / 4 GB / 256 PIDs`). Verification runs completely offline (`--network=none`) using `/factory-cache`.

### 3. Deterministic Repository Intelligence & Versioned Contracts (`internal/contracts`, `internal/verify`)
- **No premature vector DB:** Stage 1 inspects manifests (`go.mod`, `package.json`, `tsconfig.json`, lockfiles, `pyproject.toml`, `.golangci.yml`, etc.) to emit a validated `repo_profile/v1`.
- **Structured evidence:** Every handoff between workflow stages uses validated `v1` schemas (`repo_profile/v1`, `implementation_plan/v1`, `task_assignment/v1`, `agent_result/v1`, `verification_report/v1`, `review_report/v1`). Missing linters or security scanners are recorded as `not_configured` and surfaced in `known_limitations`.

---

## Repository Layout

```text
engineering-factory/
├── .github/workflows/
│   └── ci.yml                 # Self-hosting CI (Go vet/race tests, Dashboard build, Terraform validate)
├── apps/
│   └── dashboard/             # Separately deployable Next.js 15 + TypeScript + Tailwind control-plane UI (SSE logs + GitHub OAuth / password gate)
├── cmd/
│   ├── factory/               # Local CLI (repo onboard/inspect/detect, workflow list/inspect/cancel)
│   ├── factory-api/           # HTTP control-plane JSON + SSE API server (with CORS)
│   └── factory-worker/        # Durable workflow worker polling PostgreSQL
├── deploy/
│   └── Caddyfile              # Automatic HTTPS reverse proxy (dashboard, SSE streaming, API, signed webhooks)
├── design-system/
│   └── engineering-factory/   # Persisted UI/UX design system tokens (MASTER.md)
├── internal/
│   ├── agent/                 # Provider-neutral Agent interface, RouterAgent, Claude (Docker/CLI), Codex CLI, Gemini CLI & stub adapters
│   ├── api/                   # HTTP JSON & SSE handlers, Bearer auth middleware, triggers & CORS
│   ├── artifacts/             # ArtifactStore interface + path-safe local filesystem store
│   ├── contracts/             # Versioned v1 JSON contracts, validators, provider interfaces
│   ├── domain/                # Core entities, trigger rules/events, TaskLogEvent, Task state machine, metrics
│   ├── engine/                # Custom PostgreSQL-backed durable workflow engine
│   ├── github/                # GitHub REST client (GitHub App RS256 installation tokens + PAT + native Check Runs & PR comments)
│   ├── notify/                # Out-of-band Slack, Discord, and generic webhook notifications
│   ├── planning/              # Provider-neutral Planner interface, Anthropic API, Claude CLI & heuristic
│   ├── proxy/                 # Host-side Anthropic egress proxy (injects API key outside containers)
│   ├── repo/                  # Bare-mirror sync, standalone clones, existing-branch checkout, stack detector, git ops, GC
│   ├── review/                # Fresh read-only independent Reviewer (Anthropic API, Claude CLI & heuristic)
│   ├── sandbox/               # Hardened two-phase Docker runner
│   ├── store/                 # PostgreSQL (pgxpool + embedded migrations) & in-memory stores
│   ├── triggers/              # HMAC-SHA256 webhook parsers (GitHub issues/CI/PR reviews, Sentry, Custom), dedupe, circuit breakers & scheduler
│   ├── verify/                # Baseline & post-change structured verification runner
│   └── workflow/              # Durable onboarding and Stages 2-5 task pipeline workflows
├── migrations/                # Embedded SQL schema migrations (001-006)
├── sandbox-images/            # Non-root Dockerfiles for Go, Node.js/TS, Python, and Claude Code agent
├── docs/
│   ├── adr/001-mvp-architecture.md
│   ├── cloud-deployment.md    # Manual VPS / Docker Compose cloud guide
│   ├── domain-and-contracts.md
│   └── terraform-deployment.md # Full AWS & GCP Terraform provisioning guide
├── infra/
│   └── terraform/
│       ├── aws/               # VPC, EC2, Elastic IP, SSM, Route 53 + cloud-init stack
│       └── gcp/               # VPC, Compute Engine, Static IP, IAP SSH, Cloud DNS + startup stack
├── Dockerfile.api             # Production image for factory-api
├── Dockerfile.worker          # Production image for factory-worker (with Docker CLI + git)
├── docker-compose.yml         # Local development PostgreSQL 16
├── docker-compose.prod.yml    # Full 24/7 cloud stack (Caddy + Postgres + API + Worker + Dashboard)
├── .env.prod.example          # Production environment template
├── Makefile
└── go.mod                     # Minimal dependencies: pgx/v5 + yaml.v3
```

---

## Quickstart

### Prerequisites
- **Go 1.24+** (tested on Go 1.26)
- **Docker** (for PostgreSQL and isolated verification sandboxes)
- **Git**
- **GitHub token** for private repos or higher rate limits (`GITHUB_TOKEN`, `GH_TOKEN`, or `gh auth login`)

### 1. Build & Run Local Stack Detection (Zero Infrastructure)

Test deterministic repository inspection immediately against any local directory:

```bash
make build
./bin/factory repo detect .
```

### 2. Start PostgreSQL & Build Sandbox Images

```bash
make up
make sandbox-images
```

### 3. Start the Control Plane & Worker

In terminal 1:
```bash
make run-api
```

In terminal 2:
```bash
make run-worker
```

### 4. Onboard a Repository & Inspect Results

```bash
# Enqueue durable Stage 1 onboarding (clone mirror -> detect profile -> run offline baseline checks)
./bin/factory repo onboard owner/repo

# Watch durable workflow state and step-by-step audit history
./bin/factory workflow list
./bin/factory workflow inspect <workflow-run-id>

# Inspect the detected RepoProfile (v1) and structured VerificationReport (v1)
./bin/factory repo list
./bin/factory repo inspect owner/repo
./bin/factory repo baseline <repo-id>
```

Use `--skip-baseline` on `factory repo onboard` if you want to onboard and inspect a repository's structure without running Docker checks yet.

### 5. Launch the Standalone Next.js Dashboard or Use the CLI (Stages 2–6)

Start the separately deployable Next.js + TypeScript dashboard on **`http://localhost:3000`**:

```bash
make dashboard-install
make run-dashboard
```

Or drive every stage directly from the CLI:

```bash
# Submit a GitHub issue (or a manual task with --title / --desc)
./bin/factory task create --repo owner/repo --issue 42
./bin/factory task create --repo owner/repo --title "Add GitHub 5xx retry" --desc "Retry 502/503/504 with backoff"

# Inspect task status and the machine-readable implementation_plan/v1
./bin/factory task list
./bin/factory task inspect <task-id>
./bin/factory task plan <task-id>

# Approve or reject the plan (wakes the paused durable workflow via signal)
./bin/factory task approve <task-id> --comment "Looks solid"
./bin/factory task reject <task-id> --comment "Please narrow scope"

# Inspect agent/verification runs, independent review, Draft PR, and factory metrics
./bin/factory task runs <task-id>
./bin/factory task review <task-id>
./bin/factory task pr <task-id>
./bin/factory metrics
./bin/factory repo policy --max-concurrent 2 --max-repairs 2 <repo-id>
```

---

## Cloud Deployment & 24/7 Autonomous Triggers

Run Engineering Factory continuously on any Linux VPS or cloud VM (Hetzner, DigitalOcean, AWS EC2, GCP Compute Engine) with zero laptop dependency:

```bash
cp .env.prod.example .env.prod
# Fill in FACTORY_DOMAIN, POSTGRES_PASSWORD, FACTORY_API_AUTH_TOKEN, GITHUB_TOKEN (or GitHub App),
# plus your preferred harness execution mode below:
```

Choose whichever **Harness Execution Mode** fits your workflow:

1. **Cloud API Keys (24/7, laptop closed — recommended for teams):** Set `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, and/or `GEMINI_API_KEY` in `.env.prod` (keys stay strictly on the host multi-provider egress proxy), then run:
   ```bash
   make sandbox-images
   docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
   ```
2. **Cloud Subscription Auth (24/7, laptop closed — no API keys):** Run `claude setup-token` locally and set `CLAUDE_CODE_OAUTH_TOKEN` in `.env.prod` (or set `CLAUDE_AUTH_DIR` / `CODEX_AUTH_DIR` / `GEMINI_AUTH_DIR` to host-logged-in CLI auth folders), then launch `docker-compose.prod.yml`.
3. **Hybrid Cloud Control Plane + Local Harness Worker (uses your local `claude` / `codex` / `gemini` / `agy` CLI):** Run only the lightweight control plane in the cloud (Caddy + Postgres bound to `127.0.0.1:5432` + API + Dashboard) and connect your Mac/PC or home server as the worker over SSH/SSM/IAP/Tailscale:
   ```bash
   # On cloud VM (or set enable_cloud_worker = false in Terraform):
   make up-controlplane

   # On your local machine (tunnel Postgres over SSH, AWS SSM, GCP IAP, or Tailscale):
   ssh -N -L 5433:127.0.0.1:5432 user@your-cloud-vm
   DATABASE_URL="postgres://factory:<pass>@127.0.0.1:5433/factory?sslmode=disable" make run-local-worker
   ```

Key autonomous & v2 capabilities built in:
- **Configurable Trigger Rules (UI & API):** Create webhook rules for **GitHub** (`issues.labeled`, `workflow_run.failed`, `pull_request_review` / `pull_request_review_comment`, and bi-directional `/factory fix`, `/factory approve <task-id>`, `/factory reject <task-id>` comments), **Sentry** production exceptions, **Custom JSON** dot-path webhooks from any external system, or **Recurring Schedules**.
- **PR Review-Comment Feedback Loop:** Leaving a review (`changes_requested`) or inline PR review comment on a Conductor-authored Draft PR automatically checks out the existing PR branch, applies the requested changes, re-verifies offline, pushes a follow-up commit, and posts a summary comment—with bot-loop and `max_recursion_depth` protection.
- **Live Streaming Execution Logs (SSE):** Watch workflow stages, coding-agent stdout/stderr, offline verification checks, and independent review stream line-by-line into the dashboard's **Live Logs** terminal (`GET /api/v1/tasks/{id}/logs/stream`).
- **GitHub App Auth & Native PR Check Runs:** Configure `GITHUB_APP_ID`, `GITHUB_APP_INSTALLATION_ID`, and `GITHUB_APP_PRIVATE_KEY` for pure-stdlib RS256 short-lived installation tokens and native `Conductor Verification` GitHub Check Runs attached directly to every PR commit.
- **Harness-First Execution (Claude Code, Codex, Gemini, Antigravity & Custom CLIs):** Planning (`HarnessPlanner`), implementation, **session-resumed repair loops** (`--resume <session_id>`), and fresh zero-memory independent review (`HarnessReviewer`) all execute directly through real industry coding harnesses inside the repo workspace—no separate raw-LLM wrapper required.
- **Multi-Provider Host Egress Proxy & Live Stream-JSON Logs:** Raw `ANTHROPIC_API_KEY`, `OPENAI_API_KEY`, and `GEMINI_API_KEY` stay strictly on the host proxy while containerized harnesses (`claude-docker`, `codex-docker`, `gemini-docker`) stream live parsed tool calls and reasoning events (`stream-json` / `--json`) directly into the dashboard's **Live Logs** SSE terminal.
- **Built-in Dashboard Authentication:** Protect public cloud deployments with **GitHub OAuth** (`GITHUB_OAUTH_CLIENT_ID`, `GITHUB_OAUTH_CLIENT_SECRET`, `GITHUB_ALLOWED_USERS`) and/or an operator **Password Gate** (`DASHBOARD_PASSWORD`) using HttpOnly HMAC-SHA256 sessions, while keeping local dev zero-config and open.
- **Hard Safety Circuit Breakers:** Per-rule HMAC-SHA256 webhook verification, cooldown deduplication windows, `max_recursion_depth` loop prevention, and a UTC daily USD spend cap (`FACTORY_DAILY_BUDGET_USD`).

See [docs/terraform-deployment.md](docs/terraform-deployment.md) for one-command **AWS** & **GCP** Terraform provisioning (`infra/terraform/aws` and `infra/terraform/gcp`), or [docs/cloud-deployment.md](docs/cloud-deployment.md) for manual VPS setup.

---

## Customizing Detection (`.factory.yaml`)

When auto-detection isn't enough, pin a custom sandbox image, bootstrap steps, or check commands by adding an optional `.factory.yaml` to the target repository root (or passing `override_config` via the API so the target repo stays untouched):

```yaml
sandbox_image: factory-sandbox-go:latest
bootstrap_commands:
  - go mod download
checks:
  - kind: unit-tests
    command: go test -race ./...
  - kind: lint
    command: golangci-lint run
instructions: |
  Wrap all errors with fmt.Errorf and add table-driven unit tests.
skills:
  - .factory/skills/security.md
mcp_servers:
  docs:
    command: npx
    args: ["-y", "@modelcontextprotocol/server-filesystem", "/workspace"]
```

---

## HTTP API Reference

All endpoints speak JSON on `FACTORY_ADDR` (default `:8080`).

| Method | Endpoint | Description |
|---|---|---|
| `GET` | `/healthz` | Health check |
| `GET` | `/api/v1/metrics` | Reliability, verification, repair, cost, and speed metrics |
| `POST` | `/api/v1/repos/onboard` | Enqueue a durable repository onboarding workflow (`{"repo": "owner/name", "skip_baseline": false}`) |
| `GET` | `/api/v1/repos` | List onboarded repositories |
| `GET` | `/api/v1/repos/{id}` | Fetch repository metadata and `repo_profile/v1` |
| `PATCH` | `/api/v1/repos/{id}/policy` | Update per-repository concurrency, max repairs, and default agent/model routing |
| `GET` | `/api/v1/repos/by-slug?slug=owner/name` | Lookup repository by `owner/name` |
| `GET` | `/api/v1/repos/{id}/baseline` | Fetch latest baseline `verification_report/v1` |
| `GET` | `/api/v1/workflows` | List recent workflow runs |
| `GET` | `/api/v1/workflows/{id}` | Inspect a workflow run and all recorded `workflow_steps` |
| `POST` | `/api/v1/workflows/{id}/cancel` | Request cancellation of a pending, running, or waiting workflow |
| `POST` | `/api/v1/workflows/{id}/signals` | Deliver a durable signal (`{"name": "...", "payload": {...}}`) to wake a waiting workflow |
| `POST` | `/api/v1/tasks` | Submit a GitHub issue, PR follow-up (`pr_number`/`branch_name`), or manual task with optional provider/model overrides |
| `GET` | `/api/v1/tasks` | List tasks (optional `?repository_id=...&status=...`) |
| `GET` | `/api/v1/tasks/{id}` | Inspect a task along with its latest plan, review, PR, and workflow run |
| `GET` | `/api/v1/tasks/{id}/plan` | Fetch the latest machine-readable `implementation_plan/v1` record |
| `GET` | `/api/v1/tasks/{id}/runs` | List all `agent_runs` and `verification_runs` for a task |
| `GET` | `/api/v1/tasks/{id}/logs` | Fetch persisted execution log events (optional `?after_id=...&limit=...`) |
| `GET` | `/api/v1/tasks/{id}/logs/stream` | Live Server-Sent Events (`text/event-stream`) stream of task execution logs |
| `GET` | `/api/v1/tasks/{id}/review` | Fetch the independent `review_report/v1` for a task |
| `GET` | `/api/v1/tasks/{id}/diff` | Fetch the persisted unified git diff, changed files, and diff stats for a task |
| `GET` | `/api/v1/tasks/{id}/pr` | Fetch the created Draft PR record for a task |
| `POST` | `/api/v1/tasks/{id}/approve` | Approve a pending plan and wake the paused workflow |
| `POST` | `/api/v1/tasks/{id}/revise` | Request iterative plan revisions with human feedback (regenerates plan v2+) |
| `POST` | `/api/v1/tasks/{id}/reject` | Reject a pending plan and mark the task rejected |
| `GET` | `/api/v1/budget` | Daily UTC LLM spend vs `FACTORY_DAILY_BUDGET_USD` circuit-breaker status |
| `GET` | `/api/v1/triggers` | List configured autonomous trigger rules (optional `?repository_id=...`) |
| `POST` | `/api/v1/triggers` | Create a GitHub, Linear, Jira, Sentry, Custom JSON, or Scheduled trigger rule |
| `PATCH` | `/api/v1/triggers/{id}` | Toggle `enabled`, update `autonomy_mode`, filters, cooldown, or recursion cap |
| `DELETE` | `/api/v1/triggers/{id}` | Delete a trigger rule |
| `GET` | `/api/v1/triggers/events` | Audit ledger of recent inbound webhook & scheduled trigger evaluations |
| `POST` | `/api/v1/webhooks/{github,linear,jira,sentry,custom}/{rule_id}` | Signed HMAC-SHA256 inbound webhook receiver (publicly reachable, verified per rule) |
| `POST` | `/api/v1/webhooks/slack/actions` | Signed Slack Block Kit interactive callback (`Approve Plan` / `Reject Plan` buttons) |

---

## Configuration

| Variable | Default | Used By | Purpose |
|---|---|---|---|
| `DATABASE_URL` | `postgres://factory:factory_dev_password@localhost:5432/factory?sslmode=disable` | `factory-api`, `factory-worker` | PostgreSQL connection string |
| `FACTORY_ADDR` | `:8080` | `factory-api` | HTTP server bind address |
| `FACTORY_CORS_ORIGINS` | `http://localhost:3000,http://127.0.0.1:3000` | `factory-api` | Comma-separated allowed browser origins for the standalone dashboard |
| `FACTORY_API_INTERNAL_URL` | `http://localhost:8080` | `apps/dashboard` | Upstream API URL used by Next.js server-side `/api/factory/*` proxy route |
| `FACTORY_API_AUTH_TOKEN` | *(empty = local open mode)* | `factory-api`, `apps/dashboard`, `factory` CLI | Shared Bearer token protecting `/api/v1/*` (injected server-side by dashboard) |
| `FACTORY_DAILY_BUDGET_USD` | `0` *(uncapped)* | `factory-api`, `factory-worker` | Hard UTC daily USD spend cap that pauses autonomous trigger intake when exceeded |
| `FACTORY_NOTIFY_WEBHOOK_URL` | *(optional)* | `factory-api`, `factory-worker` | Slack, Discord, or generic webhook URL for plan-approval, Draft PR, and escalation alerts |
| `FACTORY_AGENT_IMAGE` | `factory-sandbox-agent:latest` | `factory-worker` | Container image used by `claude-docker` sandboxed coding agent |
| `FACTORY_DATA_DIR` | `./data` | `factory-worker` | Local root for bare mirrors, task workspaces, and raw log artifacts |
| `FACTORY_API_URL` | `http://localhost:8080` | `factory` CLI | Control-plane API base URL |
| `GITHUB_TOKEN` / `GH_TOKEN` | Falls back to `gh auth token` | `factory-worker` | GitHub REST API and HTTPS clone authentication |
| `GITHUB_APP_ID` / `GITHUB_APP_INSTALLATION_ID` / `GITHUB_APP_PRIVATE_KEY` | *(optional)* | `factory-worker` | GitHub App RS256 short-lived installation token auth (enables native PR Check Runs) |
| `GITHUB_OAUTH_CLIENT_ID` / `GITHUB_OAUTH_CLIENT_SECRET` / `GITHUB_ALLOWED_USERS` | *(optional)* | `apps/dashboard` | Built-in GitHub OAuth login & username allowlist for the Conductor Dashboard |
| `DASHBOARD_PASSWORD` / `DASHBOARD_SESSION_SECRET` | *(optional)* | `apps/dashboard` | Built-in operator password gate & HMAC-SHA256 cookie signing secret |
| `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` / `GEMINI_API_KEY` | *(optional if using local authenticated CLIs)* | `factory-worker` | Host-side multi-provider egress proxy credentials for containerized harnesses |
| `CLAUDE_BIN` / `CODEX_BIN` / `GEMINI_BIN` / `AGY_BIN` | *(auto-discovered from PATH)* | `factory-worker` | Explicit paths to local Claude Code, OpenAI Codex, Google Gemini, or Antigravity (`agy`) CLI binaries |
| `FACTORY_CUSTOM_HARNESS_CMD` | *(optional)* | `factory-worker` | Shell command template for any pluggable CLI harness (`opencode`, `aider`, etc.) |
| `CLAUDE_MODEL` / `CODEX_MODEL` / `GEMINI_MODEL` / `AGY_MODEL` | *(harness default)* | `factory-worker` | Optional default model override per coding harness |
| `FACTORY_PLANNER` | `harness` (`HarnessPlanner` via active harness) | `factory-worker` | Force `harness`, `claude-cli`, `anthropic`, or `heuristic` |
| `FACTORY_AGENT` | `auto` (`claude-docker` -> `codex-docker` -> `gemini-docker` -> `claude-cli` -> `codex-cli` -> `gemini-cli` -> `agy-cli` -> `custom-cli` -> `stub`) | `factory-worker` | Default coding harness (overridable per repo or per task) |
| `FACTORY_REVIEWER` | `harness` (fresh read-only `HarnessReviewer` session) | `factory-worker` | Force `harness`, `claude-cli`, `anthropic`, or `heuristic` |
| `FACTORY_WORKER_CONCURRENCY` | `1` | `factory-worker` | Global concurrent workflow slots on this worker |
| `FACTORY_PROXY_ADDR` | `127.0.0.1:0` | `factory-worker` | Host bind address for the Anthropic egress proxy |
| `FACTORY_DRY_RUN` / `FACTORY_SKIP_PUSH` | `false` | `factory-worker` | Set to `true` for local dry runs (skips git push & GitHub PR creation) |

---

## Roadmap

- [x] **Stage 1 — Repository Onboarding:** GitHub metadata sync, host bare mirrors, standalone Docker-safe checkouts, Go/Node/Python stack detection, two-phase hardened Docker baseline verification, custom durable workflow engine, HTTP API, and CLI.
- [x] **Stage 2 — Issue Analysis & Planning:** GitHub issue intake and manual tasks, deterministic repository context gathering, provider-neutral `Planner` (`AnthropicPlanner` + offline `HeuristicPlanner`), validated `implementation_plan/v1` persistence, human approval/rejection via `engine.AwaitSignal`, and `/api/v1/tasks/*` API + CLI.
- [x] **Stage 3 — Agent Execution:** Host-side Anthropic API egress proxy (`internal/proxy`), provider-neutral `Agent` (`ClaudeCodeAgent` + `StubAgent`), isolated task branches (`factory/<slug>`), task-to-commit traceability trailers, and `agent_runs` persistence.
- [x] **Stage 4 — Verification & Bounded Repair:** Offline post-implementation verification with `DiffStats`, truncated failure log diagnostics fed back via `RepairContext`, bounded repair loop (configurable per-repo `default_max_repairs`), and safe `needs_human` escalation with workspace preservation.
- [x] **Stage 5 — Independent Review & Draft PR Delivery:** Fresh read-only diff reviewer (`AnthropicReviewer` + `HeuristicReviewer`), review block gating, host-side branch push, evidence-backed Draft GitHub PR creation, and `/api/v1/tasks/{id}/{runs,review,pr}` API + CLI.
- [x] **Stage 6 — Parallel Engineering & Operational Controls:** Priority & per-repo concurrency fairness in `FOR UPDATE SKIP LOCKED` claiming, `PATCH /api/v1/repos/{id}/policy`, periodic workspace GC sweeper, Section 14 reliability/cost metrics (`/api/v1/metrics`), and a separately deployable Next.js 15 + TypeScript operational dashboard (`apps/dashboard`, with standalone `Dockerfile`).
- [x] **Cloud & Autonomous Mode:** 24/7 `docker-compose.prod.yml` stack with Caddy auto-TLS, Bearer API auth, containerized Claude Code agent (`sandbox-images/agent/Dockerfile`), HMAC-SHA256 webhook engine (GitHub issues/CI/`/factory` commands, Sentry, Custom JSON dot-paths), recurring interval scheduler, cooldown deduplication, recursion & daily USD budget circuit breakers, Slack/Discord notifications, and Dashboard Triggers & Autonomy control panel.
- [x] **Conductor v2 — End-to-End Autonomy & Operations:** Self-hosting GitHub Actions CI (`.github/workflows/ci.yml`), recursive PR review-comment auto-responder (checks out existing PR branch, pushes follow-up commits & comments with bot-loop guard), live SSE execution log streaming (`task_log_events` + Dashboard Live Logs terminal), pure-stdlib GitHub App RS256 authentication + native PR Check Runs, multi-agent/multi-model routing (`claude-docker`, `claude-cli`, `codex-cli`, `gemini-cli`), and built-in Dashboard GitHub OAuth + Password login with reviewer attribution.
- [x] **Conductor v3 — Harness-First Platform & Team Workflows:** 100% harness-first planning (`HarnessPlanner`), session-resumed repair loops (`--resume`), fresh zero-memory `HarnessReviewer`, live `stream-json` parsing, Antigravity (`agy-cli`) + pluggable custom CLI + containerized `codex-docker`/`gemini-docker`, multi-provider host egress proxy + cloud OAuth / hybrid local worker modes, iterative Plan Revision loop (`POST /api/v1/tasks/{id}/revise`), built-in Unified Diff viewer (`GET /api/v1/tasks/{id}/diff`), interactive Slack Block Kit approval buttons, Linear & Jira HMAC webhook triggers, pure-stdlib S3/R2/GCS artifact store, per-repo `.factory.yaml` instructions/skills/MCP config injection, and multi-harness benchmark CLI (`./bin/factory eval`).

---

## Development

```bash
make vet    # Static analysis (go vet ./...)
make test   # Full unit + workflow test suite with race detector (go test -race ./...)
make build  # Build bin/factory, bin/factory-api, bin/factory-worker
```

## Design Documents

- [Project Brief](engineering-factory-brief.md) — Product vision, principles, metrics, and stage exit criteria.
- [ADR-001: MVP Architecture](docs/adr/001-mvp-architecture.md) — Settled architecture decisions, isolation boundaries, and guardrails.
- [Domain Model & Versioned Contracts (`v1`)](docs/domain-and-contracts.md) — Entities, task state machine, Go interfaces, and JSON schemas.
- [Cloud Deployment & Autonomous Setup Guide](docs/cloud-deployment.md) — Production Docker Compose, Caddy HTTPS, webhooks, and circuit breakers.
- [AWS & GCP Terraform Deployment Guide](docs/terraform-deployment.md) — Complete IaC provisioning for AWS (`infra/terraform/aws`) and GCP (`infra/terraform/gcp`).
