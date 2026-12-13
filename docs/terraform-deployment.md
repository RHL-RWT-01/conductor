# Deploying Conductor to AWS or GCP with Terraform

This guide provisions the entire **Conductor** (Engineering Factory) 24/7 cloud infrastructure from scratch on either **AWS** or **Google Cloud (GCP)** using Terraform.

Once applied, Terraform creates an isolated VPC, firewall/security rules, static public IP, hardened Ubuntu 24.04 compute host, and automatically bootstraps:
1. Docker Engine + Docker Compose plugin
2. Host-side isolated sandbox images (`Go`, `Node.js/TS`, `Python`, `Claude Code agent`)
3. **Caddy** reverse proxy with automatic Let's Encrypt HTTPS
4. **PostgreSQL 16** durable workflow engine & domain store
5. **`factory-api`** (Bearer-authenticated control plane + public HMAC-SHA256 webhook intake)
6. **`factory-worker`** (durable executor + recurring trigger scheduler + host Anthropic egress proxy)
7. **Conductor Dashboard** (Next.js standalone UI with server-side Bearer injection)

---

## Architecture

```mermaid
flowchart LR
    Internet["Browser / GitHub / Sentry / Custom Webhooks"] -->|"HTTPS :443\n(Auto Let's Encrypt)"| Caddy["Caddy Reverse Proxy"]
    Caddy -->|"/"| Dashboard["Conductor Dashboard\n(Next.js + Server-Side Bearer Proxy)"]
    Caddy -->|"/api/v1/webhooks/*"| API["factory-api\n(HMAC-SHA256 Verified)"]
    Dashboard -->|"/api/factory/*"| API
    API --> PG[("PostgreSQL 16\nDurable Workflows & Triggers")]
    PG <-->|"FOR UPDATE SKIP LOCKED"| Worker["factory-worker\n(Scheduler + Host Egress Proxy)"]
    Worker -->|"Docker Socket\n(/var/lib/factory)"| Sandbox["Ephemeral Docker Sandboxes\n(--cap-drop=ALL, --network=none verify)"]
    Worker -->|"Draft PRs"| GitHub["GitHub REST API"]
    Worker -->|"Alerts"| Notify["Slack / Discord Webhook"]
```

---

## Sizing & Estimated Monthly Cost

Because `factory-worker` runs sibling Docker containers (Claude Code agent + offline verification sandboxes alongside PostgreSQL and Next.js), **4 vCPU / 16 GB RAM** with a **100 GB SSD** is the recommended baseline.

| Cloud | Default Instance | Specs | Approx. Monthly Cost (On-Demand) | Budget Alternative (1 concurrent task) |
|---|---|---|---|---|
| **AWS** | `t3.xlarge` | 4 vCPU, 16 GB RAM, 100 GB gp3 | ~$130/mo | `t3.large` (2 vCPU, 8 GB RAM, ~$68/mo) |
| **GCP** | `e2-standard-4` | 4 vCPU, 16 GB RAM, 100 GB pd-balanced | ~$108/mo | `e2-standard-2` (2 vCPU, 8 GB RAM, ~$58/mo) |

---

## Choose Your Execution Mode (All 3 Supported)

| Mode | Laptop Closed 24/7? | Credentials Needed | Terraform Variables |
|---|---|---|---|
| **Option A: Cloud API Keys** *(recommended for teams)* | Yes | `anthropic_api_key`, `openai_api_key`, and/or `gemini_api_key` | `enable_cloud_worker = true` |
| **Option B: Cloud Subscription Auth** | Yes | `claude_code_oauth_token` (from `claude setup-token`) or host `*_AUTH_DIR` | `enable_cloud_worker = true` |
| **Option C: Hybrid Local Harness Worker** | Webhooks & Dashboard 24/7; tasks run whenever your Mac/PC worker is online | Your existing local `claude`, `codex`, `gemini`, or `agy` CLI login | `enable_cloud_worker = false` |

**Connecting a Hybrid Local Worker (Option C):**
PostgreSQL binds strictly to `127.0.0.1:5432` on the cloud host (zero public DB exposure). Forward port `5432` over keyless AWS SSM, GCP IAP, SSH, or Tailscale and run `make run-local-worker`:

```bash
# AWS SSM port-forward example:
aws ssm start-session --target <instance_id> \
  --document-name AWS-StartPortForwardingSession \
  --parameters '{"portNumber":["5432"],"localPortNumber":["5433"]}'

# GCP IAP tunnel example:
gcloud compute start-iap-tunnel conductor-host 5432 --local-host-port=localhost:5433 --zone=us-central1-a

# Start your local harness worker pointed at the cloud queue:
DATABASE_URL="postgres://factory:$(terraform output -raw postgres_password)@127.0.0.1:5433/factory?sslmode=disable" \
FACTORY_AGENT=claude-cli \
make run-local-worker
```

---

## Prerequisites

Install and authenticate the required tools locally:

1. **Terraform `>= 1.6.0`** (`brew install terraform`)
2. **A domain or subdomain** you control (e.g. `conductor.yourdomain.com`) so Caddy can issue a real Let's Encrypt TLS certificate.
3. **GitHub Personal Access Token (Fine-Grained PAT)** with `Contents: Read & Write`, `Pull requests: Read & Write`, `Issues: Read & Write`, and `Metadata: Read` on the repositories you want Conductor to work on (plus read access to this repository if private).
4. **Anthropic API Key** (`sk-ant-...`) — injected strictly into the host egress proxy; never mounted into sandbox containers.
5. **Cloud CLI** for your chosen provider:
   - AWS: `aws` CLI v2 (`brew install awscli`) + Session Manager plugin (`brew install --cask session-manager-plugin`)
   - GCP: `gcloud` CLI (`brew install --cask google-cloud-sdk`)

---

## Option A: Deploy to AWS

Terraform files live in [`infra/terraform/aws/`](../infra/terraform/aws/).

### 1. Authenticate AWS CLI

```bash
aws configure
# Verify active identity
aws sts get-caller-identity
```

### 2. Configure Variables

```bash
cd infra/terraform/aws
cp terraform.tfvars.example terraform.tfvars
```

Edit `terraform.tfvars` (this file is gitignored):

```hcl
aws_region          = "us-east-1"
name_prefix         = "conductor"
instance_type       = "t3.xlarge"
root_volume_size_gb = 100

domain          = "conductor.yourdomain.com"
route53_zone_id = "" # Optional: set your Route 53 Hosted Zone ID to create the A record automatically

repo_url    = "https://github.com/RHL-RWT-01/conductor.git"
repo_branch = "main"

# Keep SSH closed and use keyless AWS SSM Session Manager (recommended)
allowed_ssh_cidrs = []
ssh_public_key    = ""

github_token      = "github_pat_..."
anthropic_api_key = "sk-ant-..."

# Leave empty to auto-generate strong random secrets
postgres_password = ""
api_auth_token    = ""

worker_concurrency = 2
daily_budget_usd   = 20
notify_webhook_url = "" # Optional Slack or Discord webhook URL
```

> **Security Tip:** Instead of putting secrets inside `terraform.tfvars`, you can export them as environment variables:
> ```bash
> export TF_VAR_github_token="github_pat_..."
> export TF_VAR_anthropic_api_key="sk-ant-..."
> ```

### 3. Provision Infrastructure

```bash
terraform init
terraform plan
terraform apply
```

When `terraform apply` finishes (~60 seconds), note the outputs:
- `public_ip` — Static Elastic IP
- `dashboard_url` — `https://conductor.yourdomain.com`
- `ssm_session_command` — Keyless shell access into the VM
- `dns_instruction` — DNS record to create (skip if `route53_zone_id` was provided)

To retrieve the auto-generated API Bearer token for local CLI access:
```bash
terraform output -raw api_auth_token
```

### 4. Point DNS & Watch Bootstrap Complete

If you did not set `route53_zone_id`, create a DNS **`A`** record:
```text
conductor.yourdomain.com  ->  <public_ip>
```

The VM takes **~4–6 minutes** on first boot to install Docker, build the 4 sandbox images (`Go`, `Node`, `Python`, `Claude Code`), and start the production Compose stack. Watch progress live via keyless SSM:

```bash
# Run the ssm_session_command printed by terraform output
aws ssm start-session --region us-east-1 --target <instance_id>

# Inside the instance:
sudo tail -f /var/log/conductor-bootstrap.log
```

Once you see `Conductor bootstrap complete.`, check all 5 containers:
```bash
sudo docker compose -f /opt/conductor/docker-compose.prod.yml ps
```

---

## Option B: Deploy to Google Cloud (GCP)

Terraform files live in [`infra/terraform/gcp/`](../infra/terraform/gcp/).

### 1. Authenticate Google Cloud CLI

```bash
gcloud auth login
gcloud auth application-default login
gcloud config set project YOUR_GCP_PROJECT_ID
```

### 2. Configure Variables

```bash
cd infra/terraform/gcp
cp terraform.tfvars.example terraform.tfvars
```

Edit `terraform.tfvars` (gitignored):

```hcl
project_id        = "your-gcp-project-id"
region            = "us-central1"
zone              = "us-central1-a"
name_prefix       = "conductor"
machine_type      = "e2-standard-4"
boot_disk_size_gb = 100

domain                 = "conductor.yourdomain.com"
cloud_dns_managed_zone = "" # Optional: Cloud DNS managed zone name for automatic A record

repo_url    = "https://github.com/RHL-RWT-01/conductor.git"
repo_branch = "main"

# Keep public port 22 closed; use keyless Google IAP SSH (recommended)
allowed_ssh_cidrs = []

github_token      = "github_pat_..."
anthropic_api_key = "sk-ant-..."

postgres_password = ""
api_auth_token    = ""

worker_concurrency = 2
daily_budget_usd   = 20
notify_webhook_url = "" # Optional Slack or Discord webhook URL
```

### 3. Provision Infrastructure

```bash
terraform init
terraform plan
terraform apply
```

Terraform enables `compute.googleapis.com`, creates an isolated VPC, static external IP, IAP-only SSH + HTTPS firewall rules, least-privilege VM service account, Shielded Ubuntu 24.04 VM, and optional Cloud DNS record.

### 4. Point DNS & Watch Bootstrap Complete

If you did not set `cloud_dns_managed_zone`, create a DNS **`A`** record pointing `conductor.yourdomain.com` to `terraform output -raw static_ip`.

Connect via keyless Google IAP SSH to monitor first-boot progress (~4–6 minutes):

```bash
gcloud compute ssh conductor-host \
  --project=YOUR_GCP_PROJECT_ID \
  --zone=us-central1-a \
  --tunnel-through-iap

# Inside the VM:
sudo tail -f /var/log/conductor-bootstrap.log
sudo docker compose -f /opt/conductor/docker-compose.prod.yml ps
```

---

## Post-Deployment Verification & Autonomous Setup

### 1. Verify HTTPS & Health

```bash
curl -fsS https://conductor.yourdomain.com/healthz
# Expected: {"status":"ok"}
```

### 2. Open & Authenticate the Conductor Dashboard

Visit `https://conductor.yourdomain.com`.
The Next.js server automatically injects `Authorization: Bearer $FACTORY_API_AUTH_TOKEN` server-side via `/api/factory/*` (including unbuffered SSE log streaming) without exposing tokens to the browser.

**Built-in Dashboard Protection (Recommended for Cloud):**
Conductor ships with built-in session authentication (`HttpOnly`, `SameSite=Lax`, HMAC-SHA256 signed cookie) that activates automatically whenever you configure either option in `terraform.tfvars`:
- **GitHub OAuth App:** Set `github_oauth_client_id`, `github_oauth_client_secret`, and `github_allowed_users = "your-github-handle"`. Register the OAuth callback URL as `https://<your-domain>/api/auth/github/callback`. Signed-in GitHub handles are automatically used as plan-approval reviewer attribution.
- **Operator Password Gate:** Set `dashboard_password` for instant single-team protection (can be used standalone or alongside GitHub OAuth).
- External webhooks under `/api/v1/webhooks/*` remain publicly reachable and are independently verified via per-rule HMAC-SHA256 signatures.

**Optional GitHub App Machine Auth (Native PR Check Runs):**
Set `github_app_id`, `github_app_installation_id`, and `github_app_private_key` to mint short-lived installation tokens automatically and attach native `Conductor Verification` Check Runs to every Draft PR commit.

### 3. Connect Your Local CLI to the Cloud Deployment

```bash
export FACTORY_API_URL="https://conductor.yourdomain.com"
export FACTORY_API_AUTH_TOKEN="$(cd infra/terraform/aws && terraform output -raw api_auth_token)"

./bin/factory metrics
./bin/factory repo onboard owner/your-repo
```

### 4. Configure Autonomous Webhooks & Schedules

In the dashboard, open **04 Triggers** → **New Trigger Rule**:
- **GitHub:** Select your onboarded repo, choose `Plan Gate` or `Auto Draft PR`, copy the generated **POST Webhook Endpoint** and **HMAC-SHA256 Signing Secret** into GitHub Repository → *Settings → Webhooks* (`application/json`, events: *Issues*, *Issue comments*, *Pull request reviews*, *Pull request review comments*, *Workflow runs*).
  - Label any issue `factory:auto` or comment `/factory fix` to trigger automatically.
  - Comment `/factory approve <task-id>` or `/factory reject <task-id>` from GitHub mobile/web to approve plans on the go.
  - Leave a **Request Changes** review or inline review comment on any Conductor Draft PR to trigger an automatic follow-up commit on the same PR branch.
- **Sentry:** Create a Sentry rule and paste the Webhook URL & Secret into Sentry Internal Integration.
- **Custom JSON:** Map any external alerting/monitoring JSON payload using dot-paths (`alert.title`, `alert.description`, `alert.id`).
- **Recurring Schedule:** Run periodic autonomous maintenance (e.g. every `1440` minutes for nightly flaky test/dependency audits).

---

## Day-2 Operations

### Upgrading Conductor on the Cloud Host

SSH/SSM into the host and run:

```bash
cd /opt/conductor
sudo git pull origin main
sudo make sandbox-images
sudo docker compose --env-file .env.prod -f docker-compose.prod.yml up -d --build
```

### PostgreSQL Backups

```bash
sudo docker exec factory-postgres pg_dump -U factory factory | gzip > /tmp/conductor-$(date +%F).sql.gz
```

### Storing Terraform State Remotely (Recommended for Teams)

Before sharing infrastructure across a team, configure a remote backend in `versions.tf`:
- **AWS:** S3 bucket + DynamoDB lock table (`backend "s3" {}`)
- **GCP:** GCS bucket (`backend "gcs" {}`)

> **Note:** Terraform state contains sensitive values (`github_token`, `anthropic_api_key`, `postgres_password`, `api_auth_token`). Never commit `terraform.tfstate` or `terraform.tfvars` to Git (both are already excluded in `.gitignore`).

### Teardown

To destroy all provisioned cloud resources cleanly:

```bash
cd infra/terraform/aws   # or infra/terraform/gcp
terraform destroy
```
