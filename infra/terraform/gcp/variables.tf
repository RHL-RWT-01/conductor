variable "project_id" {
  description = "GCP Project ID where Conductor will be deployed."
  type        = string
}

variable "region" {
  description = "GCP region (e.g. us-central1, europe-west4, asia-south1)."
  type        = string
  default     = "us-central1"
}

variable "zone" {
  description = "GCP compute zone inside var.region."
  type        = string
  default     = "us-central1-a"
}

variable "name_prefix" {
  description = "Resource name prefix for VPC, firewall, IP, and Compute Engine VM."
  type        = string
  default     = "conductor"
}

variable "machine_type" {
  description = "GCE machine type. Recommended: e2-standard-4 (4 vCPU, 16 GB RAM) for Docker sandboxes + Postgres + Next.js."
  type        = string
  default     = "e2-standard-4"
}

variable "boot_disk_size_gb" {
  description = "Persistent SSD boot disk size in GB (holds Docker images, Postgres, mirrors, and sandboxes)."
  type        = number
  default     = 100
}

variable "subnet_cidr" {
  description = "CIDR block for the dedicated Conductor VPC subnet."
  type        = string
  default     = "10.44.1.0/24"
}

variable "allowed_ssh_cidrs" {
  description = "Optional direct SSH CIDRs. Leave empty to restrict SSH exclusively to Google IAP (gcloud compute ssh --tunnel-through-iap)."
  type        = list(string)
  default     = []
}

variable "domain" {
  description = "Fully qualified domain name pointed at the static external IP (Caddy auto-provisions Let's Encrypt TLS)."
  type        = string
}

variable "cloud_dns_managed_zone" {
  description = "Optional Cloud DNS managed zone name. When set, Terraform creates the A record automatically."
  type        = string
  default     = ""
}

variable "repo_url" {
  description = "HTTPS Git repository URL for Conductor (supports private repos via github_token)."
  type        = string
  default     = "https://github.com/RHL-RWT-01/conductor.git"
}

variable "repo_branch" {
  description = "Git branch to deploy on the Compute Engine VM."
  type        = string
  default     = "main"
}

variable "github_token" {
  description = "GitHub PAT / machine credential (repo + PR + issues RW) used for cloning, pushing branches, and creating Draft PRs."
  type        = string
  sensitive   = true
}

variable "anthropic_api_key" {
  description = "Optional Anthropic API key (kept on host egress proxy; leave empty when using claude_code_oauth_token, OpenAI/Gemini, or hybrid local worker)."
  type        = string
  default     = ""
  sensitive   = true
}

variable "claude_code_oauth_token" {
  description = "Optional Claude Code OAuth token generated via `claude setup-token` for subscription-based 24/7 cloud execution."
  type        = string
  default     = ""
  sensitive   = true
}

variable "openai_api_key" {
  description = "Optional OpenAI API key for containerized Codex CLI (`codex-docker`, kept on host egress proxy)."
  type        = string
  default     = ""
  sensitive   = true
}

variable "gemini_api_key" {
  description = "Optional Google Gemini API key for containerized Gemini CLI (`gemini-docker`, kept on host egress proxy)."
  type        = string
  default     = ""
  sensitive   = true
}

variable "enable_cloud_worker" {
  description = "Run factory-worker + Docker sandboxes on the cloud VM (true). Set false for Hybrid Control-Plane-Only mode (connect your local Mac/PC worker over IAP/SSH/Tailscale)."
  type        = bool
  default     = true
}

variable "anthropic_model" {
  description = "Anthropic model ID for planning and agent execution."
  type        = string
  default     = "claude-sonnet-4-20250514"
}

variable "anthropic_review_model" {
  description = "Anthropic model ID for fresh read-only independent code review."
  type        = string
  default     = "claude-sonnet-4-20250514"
}

variable "postgres_password" {
  description = "PostgreSQL password. Leave empty to auto-generate a 32-character random password."
  type        = string
  default     = ""
  sensitive   = true
}

variable "api_auth_token" {
  description = "Bearer token protecting /api/v1/* endpoints. Leave empty to auto-generate a 48-character random token."
  type        = string
  default     = ""
  sensitive   = true
}

variable "worker_concurrency" {
  description = "Global concurrent workflow execution slots on factory-worker."
  type        = number
  default     = 2
}

variable "daily_budget_usd" {
  description = "Hard UTC daily LLM spend circuit breaker in USD (0 = uncapped)."
  type        = number
  default     = 20
}

variable "notify_webhook_url" {
  description = "Optional Slack, Discord, or generic webhook URL for plan approvals, Draft PRs, and escalations."
  type        = string
  default     = ""
  sensitive   = true
}

variable "github_app_id" {
  description = "Optional GitHub App ID (recommended over PAT; enables native PR Check Runs)."
  type        = string
  default     = ""
}

variable "github_app_installation_id" {
  description = "Optional GitHub App Installation ID."
  type        = string
  default     = ""
}

variable "github_app_private_key" {
  description = "Optional GitHub App RSA private key PEM (newlines are escaped automatically for .env.prod)."
  type        = string
  default     = ""
  sensitive   = true
}

variable "github_oauth_client_id" {
  description = "Optional GitHub OAuth App Client ID for built-in Conductor Dashboard login."
  type        = string
  default     = ""
}

variable "github_oauth_client_secret" {
  description = "Optional GitHub OAuth App Client Secret for built-in Conductor Dashboard login."
  type        = string
  default     = ""
  sensitive   = true
}

variable "github_allowed_users" {
  description = "Comma-separated GitHub usernames permitted to sign in to the Conductor Dashboard."
  type        = string
  default     = ""
}

variable "dashboard_password" {
  description = "Optional operator password protecting the Conductor Dashboard (can be used standalone or alongside GitHub OAuth)."
  type        = string
  default     = ""
  sensitive   = true
}

variable "dashboard_session_secret" {
  description = "Signing secret for dashboard session cookies. Leave empty to auto-generate a 48-character random secret."
  type        = string
  default     = ""
  sensitive   = true
}
