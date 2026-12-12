# Cloud Deployment & 24/7 Autonomous Operations Guide

This guide deploys Engineering Factory onto a single always-on Linux VM (Hetzner, DigitalOcean, AWS EC2, or GCP Compute Engine) with automatic HTTPS, authenticated control-plane APIs, HMAC-signed inbound webhooks, daily spend circuit breakers, and containerized Claude Code execution—so the factory operates 24/7 with your laptop closed.

---

## 1. Provision a Cloud Linux VM
- **Recommended specs:** Ubuntu 24.04 LTS, **4–8 vCPU**, **8–16 GB RAM**, **80 GB NVMe disk** (~\$20–\$50/mo).
- **Open firewall ports:** `22` (SSH), `80` (HTTP redirect), `443` (HTTPS via Caddy). Keep `5432` and `8080` private.
- Point an `A` DNS record (e.g., `factory.yourdomain.com`) to the VM's public IP.

Install Docker Engine + Compose plugin on the VM:
```bash
curl -fsSL https://get.docker.com | sh
sudo mkdir -p /var/lib/factory
```

---

## 2. Build Sandbox Images & Start the Production Stack

Clone this repository on the VM, configure `.env.prod`, build the 4 sandbox images (Go, Node/TS, Python, and Claude Code Agent), and launch:

```bash
cp .env.prod.example .env.prod
nano .env.prod   # fill FACTORY_DOMAIN, POSTGRES_PASSWORD, FACTORY_API_AUTH_TOKEN, GITHUB_TOKEN, ANTHROPIC_API_KEY

make sandbox-images
docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
```

Verify health:
```bash
curl https://factory.yourdomain.com/healthz
```

Open **`https://factory.yourdomain.com`** in your browser (or point your local CLI at the cloud factory):
```bash
export FACTORY_API_URL="https://factory.yourdomain.com"
export FACTORY_API_AUTH_TOKEN="<your-token>"
./bin/factory metrics
```

---

## 3. Configure Autonomous Triggers & Webhooks

Open the **Triggers & Autonomy** tab in the dashboard (or call `POST /api/v1/triggers`) to create trigger rules per repository. Every webhook rule automatically generates a unique `whsec_...` HMAC-SHA256 signing secret and webhook URL.

### A. GitHub Webhooks (Issues, CI Failures, & Mobile `/factory` Commands)
1. Create a **GitHub** trigger rule in the dashboard (choose `auto_draft_pr` for hands-free Draft PRs or `require_plan_approval` to gate execution).
2. In your GitHub repository → **Settings → Webhooks → Add webhook**:
   - **Payload URL:** `https://factory.yourdomain.com/api/v1/webhooks/github/<rule_id>`
   - **Content type:** `application/json`
   - **Secret:** paste the rule's `whsec_...`
   - **Events:** select **Issues**, **Issue comments**, and **Workflow runs**
3. Supported autonomous flows:
   - Label any issue with `factory:auto` → creates a task automatically.
   - Comment `/factory fix` on an issue → enqueues a task immediately.
   - Comment `/factory approve <task-id>` or `/factory reject <task-id>` from GitHub mobile → wakes a paused workflow without opening the dashboard!
   - Failed CI run on `main` → automatically creates a CI regression-fix task (guarded by recursion depth + dedupe cooldown).

### B. Sentry Error Webhooks
1. Create a **Sentry** trigger rule in the dashboard.
2. Point Sentry's Internal Integration / Alert Webhook to:
   `https://factory.yourdomain.com/api/v1/webhooks/sentry/<rule_id>`
   using the rule's `whsec_...` signing secret.
3. Repeated bursts of the same Sentry issue ID collapse into **1 task** within the configured cooldown window.

### C. Custom External Webhooks (Datadog, Grafana, PagerDuty, Scripts)
1. Create a **Custom** trigger rule and optionally map JSON dot-paths (`title_path`, `description_path`, `dedupe_key_path`, `recursion_depth_path`).
2. Sign the request body with HMAC-SHA256 in `X-Factory-Signature: sha256=<hex>` and POST to:
   `https://factory.yourdomain.com/api/v1/webhooks/custom/<rule_id>`.

### D. Recurring Scheduled Triggers (Self-Audit / Maintenance)
Create a **Schedule** trigger rule with `interval_minutes` (e.g., `1440` for daily or `10080` for weekly), `prompt_title`, and `prompt_description`. `factory-worker` evaluates due rules automatically every minute while respecting the daily USD spend cap.

---

## 4. Safety Guardrails Built Into Cloud Autonomy
- **Daily USD Budget Circuit Breaker (`FACTORY_DAILY_BUDGET_USD`):** Automatically blocks new autonomous triggers and sends a `budget_exceeded` alert once 24-hour spend reaches your cap.
- **Recursion Depth Guard (`max_recursion_depth`):** Caps self-recursive chains (e.g., CI failures on `factory/*` branches) so runaway loops cannot occur.
- **Cooldown Deduplication (`cooldown_seconds`):** Prevents alert storms from spawning duplicate tasks.
- **Draft PR Boundary:** Even in `auto_draft_pr` mode, changes must pass offline Docker verification + fresh read-only independent review and always land as a **Draft PR**—never auto-merged to production without human review.
