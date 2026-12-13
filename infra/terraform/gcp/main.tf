resource "google_project_service" "compute" {
  service            = "compute.googleapis.com"
  disable_on_destroy = false
}

resource "random_password" "postgres" {
  length  = 32
  special = false
}

resource "random_password" "api_auth" {
  length  = 48
  special = false
}

resource "random_password" "dashboard_session" {
  length  = 48
  special = false
}

locals {
  postgres_password        = var.postgres_password != "" ? var.postgres_password : random_password.postgres.result
  api_auth_token           = var.api_auth_token != "" ? var.api_auth_token : random_password.api_auth.result
  dashboard_session_secret = var.dashboard_session_secret != "" ? var.dashboard_session_secret : random_password.dashboard_session.result
}

# --- Isolated VPC & Static External IP ---

resource "google_compute_network" "this" {
  name                    = "${var.name_prefix}-vpc"
  auto_create_subnetworks = false
  depends_on              = [google_project_service.compute]
}

resource "google_compute_subnetwork" "public" {
  name          = "${var.name_prefix}-subnet"
  ip_cidr_range = var.subnet_cidr
  region        = var.region
  network       = google_compute_network.this.id
}

resource "google_compute_address" "conductor" {
  name       = "${var.name_prefix}-static-ip"
  region     = var.region
  depends_on = [google_project_service.compute]
}

# --- Firewall Rules (HTTPS/HTTP + Keyless IAP SSH) ---

resource "google_compute_firewall" "web" {
  name    = "${var.name_prefix}-allow-web"
  network = google_compute_network.this.name

  allow {
    protocol = "tcp"
    ports    = ["80", "443"]
  }

  source_ranges = ["0.0.0.0/0"]
  target_tags   = ["${var.name_prefix}-host"]
}

resource "google_compute_firewall" "iap_ssh" {
  name    = "${var.name_prefix}-allow-iap-ssh"
  network = google_compute_network.this.name

  allow {
    protocol = "tcp"
    ports    = ["22"]
  }

  # Google Identity-Aware Proxy (IAP) TCP forwarding CIDR
  source_ranges = ["35.235.240.0/20"]
  target_tags   = ["${var.name_prefix}-host"]
}

resource "google_compute_firewall" "direct_ssh" {
  count   = length(var.allowed_ssh_cidrs) > 0 ? 1 : 0
  name    = "${var.name_prefix}-allow-direct-ssh"
  network = google_compute_network.this.name

  allow {
    protocol = "tcp"
    ports    = ["22"]
  }

  source_ranges = var.allowed_ssh_cidrs
  target_tags   = ["${var.name_prefix}-host"]
}

# --- Least-Privilege VM Service Account ---

resource "google_service_account" "host" {
  account_id   = "${var.name_prefix}-host"
  display_name = "Conductor Compute Host Service Account"
}

resource "google_project_iam_member" "log_writer" {
  project = var.project_id
  role    = "roles/logging.logWriter"
  member  = "serviceAccount:${google_service_account.host.email}"
}

resource "google_project_iam_member" "metric_writer" {
  project = var.project_id
  role    = "roles/monitoring.metricWriter"
  member  = "serviceAccount:${google_service_account.host.email}"
}

# --- Compute Engine VM (Ubuntu 24.04 LTS + Docker Compose Stack) ---

resource "google_compute_instance" "conductor" {
  name                      = "${var.name_prefix}-host"
  machine_type              = var.machine_type
  zone                      = var.zone
  tags                      = ["${var.name_prefix}-host"]
  allow_stopping_for_update = true

  boot_disk {
    initialize_params {
      image = "ubuntu-os-cloud/ubuntu-2404-lts-amd64"
      size  = var.boot_disk_size_gb
      type  = "pd-balanced"
    }
  }

  network_interface {
    subnetwork = google_compute_subnetwork.public.id

    access_config {
      nat_ip = google_compute_address.conductor.address
    }
  }

  shielded_instance_config {
    enable_secure_boot          = true
    enable_vtpm                 = true
    enable_integrity_monitoring = true
  }

  service_account {
    email  = google_service_account.host.email
    scopes = ["cloud-platform"]
  }

  metadata = {
    enable-oslogin = "TRUE"
  }

  metadata_startup_script = templatefile("${path.module}/templates/startup.sh.tftpl", {
    domain                     = var.domain
    repo_url                   = var.repo_url
    repo_branch                = var.repo_branch
    postgres_password          = local.postgres_password
    api_auth_token             = local.api_auth_token
    github_token               = var.github_token
    github_app_id              = var.github_app_id
    github_app_installation_id = var.github_app_installation_id
    github_app_private_key     = replace(var.github_app_private_key, "\n", "\\n")
    anthropic_api_key          = var.anthropic_api_key
    claude_code_oauth_token    = var.claude_code_oauth_token
    openai_api_key             = var.openai_api_key
    gemini_api_key             = var.gemini_api_key
    enable_cloud_worker        = var.enable_cloud_worker
    anthropic_model            = var.anthropic_model
    anthropic_review_model     = var.anthropic_review_model
    worker_concurrency         = var.worker_concurrency
    daily_budget_usd           = var.daily_budget_usd
    notify_webhook_url         = var.notify_webhook_url
    github_oauth_client_id     = var.github_oauth_client_id
    github_oauth_client_secret = var.github_oauth_client_secret
    github_allowed_users       = var.github_allowed_users
    dashboard_password         = var.dashboard_password
    dashboard_session_secret   = local.dashboard_session_secret
  })

  depends_on = [google_project_service.compute]
}

# --- Optional Cloud DNS A Record ---

resource "google_dns_record_set" "conductor" {
  count        = var.cloud_dns_managed_zone != "" ? 1 : 0
  name         = endswith(var.domain, ".") ? var.domain : "${var.domain}."
  managed_zone = var.cloud_dns_managed_zone
  type         = "A"
  ttl          = 300
  rrdatas      = [google_compute_address.conductor.address]
}
