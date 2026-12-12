output "instance_name" {
  description = "Compute Engine instance name running Conductor."
  value       = google_compute_instance.conductor.name
}

output "static_ip" {
  description = "Static external IPv4 address for Conductor."
  value       = google_compute_address.conductor.address
}

output "dashboard_url" {
  description = "Conductor HTTPS control plane URL (Caddy provisions Let's Encrypt TLS once DNS propagates)."
  value       = "https://${var.domain}"
}

output "webhook_base_url" {
  description = "Base URL prefix for HMAC-signed inbound webhooks."
  value       = "https://${var.domain}/api/v1/webhooks"
}

output "api_auth_token" {
  description = "Bearer token configured for /api/v1/* CLI & API calls (sensitive)."
  value       = local.api_auth_token
  sensitive   = true
}

output "gcloud_ssh_command" {
  description = "Keyless IAP SSH command into the Conductor host."
  value       = "gcloud compute ssh ${google_compute_instance.conductor.name} --project=${var.project_id} --zone=${var.zone} --tunnel-through-iap"
}

output "dns_instruction" {
  description = "DNS configuration instruction."
  value       = var.cloud_dns_managed_zone != "" ? "Cloud DNS A record automatically created for ${var.domain} -> ${google_compute_address.conductor.address}" : "Create an A record: ${var.domain} -> ${google_compute_address.conductor.address}"
}
