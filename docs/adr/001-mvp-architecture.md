# ADR-001: Engineering Factory MVP Architecture

- **Status:** Accepted
- **Date:** 2026-12-11
- **Context:** Resolve Section 16 open decisions from [engineering-factory-brief.md](../../engineering-factory-brief.md) before starting Stage 1 implementation.

---

## 1. Decision Summary

| Area | Decision | Revisit Trigger |
|---|---|---|
| **Deployment model** | Local-first on developer machine (`docker-compose.yml` for PostgreSQL only) | Moving to team-shared or remote runners |
| **Application topology** | Go modular monolith: `cmd/factory-api`, `cmd/factory-worker`, `cmd/factory` (CLI) sharing `internal/` packages | Scaling individual subsystems independently |
| **Workflow orchestration** | Custom PostgreSQL-backed durable workflow engine (`internal/engine`) with `FOR UPDATE SKIP LOCKED` worker leasing, per-step checkpoint replay, backoff retries, cancellation, and durable signals | Multi-region / extreme throughput → evaluate dedicated broker or external workflow engine |
| **GitHub integration** | Fine-grained PAT / `gh` CLI token behind `github.Client` interface | Multi-repo team deployment → swap to GitHub App + webhooks |
| **Coding agent runtime** | Claude Code CLI (headless `--print` / JSON output) or Claude Agent SDK via `ANTHROPIC_API_KEY`, behind `agent.Runner` interface | Adding Antigravity (`agy`) or other providers once single-provider pipeline is stable |
| **Workspace isolation** | Cached host-side bare mirror + standalone per-task local clone (`git clone --no-hardlinks`) mounted into Docker | Untrusted / multi-tenant repos → microVMs (Firecracker / Kata / cloud sandboxes) |
| **Network & credential isolation** | Two-phase container lifecycle: Phase 1 (Bootstrap) installs deps with registry access; Phase 2 (Agent & Verify) blocks direct internet, routes agent API calls through host-side egress proxy injecting `ANTHROPIC_API_KEY`, runs verification with `--network=none` | Custom private registries or external integration tests |
| **Initial target stacks** | Go, Node.js/TypeScript, Python — auto-detected with optional `.factory.yaml` or DB-stored repo overrides | Adding Rust, Java, etc. |
| **Artifact storage** | Structured JSON (`Plan`, `VerificationReport`, `ReviewReport`) in PostgreSQL `jsonb`; raw logs/diffs on local disk behind `ArtifactStore` interface | Remote deployment → S3/GCS implementation of `ArtifactStore` |
| **Approval gates** | Explicit human approval after **Plan** (durable engine signal) and before **Merge** (GitHub PR). Draft PR opens automatically once verification and independent review pass | Team policy requiring approval prior to pushing branches |
| **MVP user interface** | CLI (`factory`) + HTTP JSON API through Stages 1–5; Next.js dashboard added once end-to-end pipeline is proven | Stage 5+ operational visibility |

---

## 2. Repository Layout (Modular Monolith)

```text
engineering-factory/
├── cmd/
│   ├── factory/               # Local CLI client talking to factory-api
│   ├── factory-api/           # HTTP control-plane API
│   └── factory-worker/        # Durable workflow worker polling PostgreSQL
├── internal/
│   ├── agent/                 # Provider-neutral Agent interface + Claude Code adapter
│   ├── artifacts/             # ArtifactStore interface + local filesystem impl
│   ├── contracts/             # Versioned v1 Go structs + JSON schema validation
│   ├── domain/                # Core domain entities and state transitions
│   ├── engine/                # Custom Postgres-backed durable workflow engine
│   ├── github/                # GitHubClient interface + PAT/REST implementation
│   ├── proxy/                 # Host-side egress proxy injecting ANTHROPIC_API_KEY
│   ├── repo/                  # Bare-mirror cache, stack/command detection, cloning
│   ├── review/                # Fresh read-only independent review orchestration
│   ├── sandbox/               # Docker lifecycle (Phase 1 bootstrap, Phase 2 exec/verify)
│   ├── store/                 # PostgreSQL repositories & migrations runner
│   ├── verify/                # Structured check runner & evidence parser
│   └── workflow/              # Workflow definitions built on internal/engine
├── migrations/                # SQL schema migrations
├── sandbox-images/            # Thin Dockerfiles for Go, Node/TS, Python sandboxes
├── docs/
│   ├── adr/
│   └── domain-and-contracts.md
├── docker-compose.yml         # PostgreSQL 16
└── go.mod
```

---

## 3. Workspace & Sandbox Isolation Model

### Why standalone task clones instead of Docker-mounted Git worktrees
A Git worktree stores a `.git` file pointing to an absolute host path inside the parent repository. Mounting only the worktree into Docker breaks `git` commands inside the container; mounting the parent `.git` directory exposes host refs and hooks to untrusted code.

Therefore:
1. `internal/repo` maintains a host-only bare mirror at `<data_dir>/mirrors/<repo_id>.git`.
2. For each task, `internal/repo` creates a standalone local clone (`git clone --no-hardlinks`) at `<data_dir>/workspaces/<task_id>/repo` on a new branch `factory/<issue-or-task-slug>`.
3. Docker mounts **only** `<data_dir>/workspaces/<task_id>/repo` at `/workspace`.
4. After the container exits, host-side Git inspects the diff, verifies commit integrity, and pushes the branch using short-lived host credentials (never exposed to the container).

### Two-phase container execution
1. **Phase 1 — Bootstrap (factory-controlled, no agent):**
   - Selects base image from detected stack/runtime version (or `.factory.yaml` / DB override).
   - Runs non-root dependency install (`go mod download`, `npm ci` / `pnpm install --frozen-lockfile`, `uv sync` / `pip install`) with registry access and caches dependency layers where safe.
2. **Phase 2 — Execution & Verification:**
   - **Agent container:** Runs with no direct internet. An explicit HTTP proxy on the host allows only `api.anthropic.com` and injects `ANTHROPIC_API_KEY` on the host side so the raw key never exists in container env or filesystem.
   - **Verification container:** Runs with `--network=none` over the same `/workspace` mount to execute unit tests, lint, type-check, and build commands deterministically.
   - **Review container:** Runs with `--network=none` (except egress proxy for the reviewer LLM), with `/workspace` mounted **read-only (`:ro`)**, using a completely fresh conversation context.

---

## 4. Custom Durable Workflow Engine (`internal/engine`) & PostgreSQL

PostgreSQL serves as both the domain store and the durable execution backend—eliminating external workflow servers and message brokers for the MVP:

- **Atomic job claiming & crash recovery (`workflow_runs`):**
  - Workers claim eligible runs (`status = 'pending' AND next_run_at <= NOW()`, or expired leases `status = 'running' AND lease_expires_at < NOW()`) using `FOR UPDATE SKIP LOCKED`.
  - A background heartbeat renews `lease_expires_at` and polls `cancel_requested`, cancelling the active `context.Context` immediately on user cancellation.
- **Step-level durability & replay (`workflow_steps`):**
  - Workflows execute side effects inside `engine.Step(ctx, rc, "step_name", fn)`.
  - Completed steps persist their typed JSON result keyed by `(workflow_run_id, step_name)`. On retry, worker restart, or signal resume, completed steps return their persisted output without re-executing.
- **Zero-cost pauses for human approval (`workflow_signals`):**
  - `engine.AwaitSignal` checks for an unconsumed signal; if absent, the run transitions to `waiting_signal` and releases its lease (holding zero worker threads/memory).
  - Sending a signal via the API inserts into `workflow_signals` and moves the run back to `pending` for immediate resume.
- **Idempotency:** Domain writes such as `verification_runs` still carry `idempotency_key = "<workflow_run_id>:<step>:<attempt>"` so retries never duplicate records.

---

## 5. Multi-Stack Detection Strategy (Stage 1)

Stage 1 inspects the cloned repository deterministically (no LLM required) to produce a `RepoProfile` (`v1`):

| Stack | Detection Signals | Runtime Version Signals | Candidate Commands |
|---|---|---|---|
| **Go** | `go.mod` | `go` directive in `go.mod` | `go test ./...`, `go vet ./...`, `golangci-lint run`, `go build ./...` |
| **Node.js / TypeScript** | `package.json`, `tsconfig.json`, lockfiles (`pnpm-lock.yaml`, `yarn.lock`, `package-lock.json`) | `.nvmrc`, `.node-version`, `package.json#engines.node` | `package.json` scripts (`test`, `lint`, `typecheck`, `build`) |
| **Python** | `pyproject.toml`, `requirements*.txt`, `setup.py`, `uv.lock`, `poetry.lock` | `.python-version`, `pyproject.toml#requires-python` | `pytest`, `ruff check`, `mypy` / `pyright` |

Overrides are supported via:
1. Control-plane DB config per repository (preferred when you do not want to modify the target repository).
2. Optional `.factory.yaml` in the target repository root.

---

## 6. Default MVP Guardrails

| Parameter | Default | Notes |
|---|---|---|
| Max repair attempts | `2` | Stops and marks task `needs_human` after exhausting attempts |
| Agent execution timeout | `15m` | Hard container kill + workspace preserved for inspection |
| Verification timeout | `10m` | Per verification run across all configured checks |
| Bootstrap timeout | `10m` | Dependency installation phase |
| Container CPU limit | `2` vCPU | Docker `--cpus=2` |
| Container memory limit | `4g` | Docker `--memory=4g` |
| Container PID limit | `256` | Docker `--pids-limit=256` |
| Container user | Non-root (`1000:1000`) | Drops all Linux capabilities (`--cap-drop=ALL`) |
| Concurrency | `1` active task | Single-task reliability first; parallelism added in Stage 6 |
| Retention | Keep failed workspaces for `7d`; clean up merged/cancelled workspaces after `24h` | Configurable GC sweep |
