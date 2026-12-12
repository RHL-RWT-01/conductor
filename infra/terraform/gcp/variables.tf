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
  description = "Anthropic API key (kept on host egress proxy; never mounted inside sandbox containers)."
  type        = string
  sensitive   = true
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
