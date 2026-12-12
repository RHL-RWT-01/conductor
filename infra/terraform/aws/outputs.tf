output "instance_id" {
  description = "EC2 instance ID running Conductor."
  value       = aws_instance.conductor.id
}

output "public_ip" {
  description = "Static Elastic IP address for Conductor."
  value       = aws_eip.conductor.public_ip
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

output "ssm_session_command" {
  description = "Keyless shell access via AWS Systems Manager Session Manager."
  value       = "aws ssm start-session --region ${var.aws_region} --target ${aws_instance.conductor.id}"
}

output "ssh_command" {
  description = "Direct SSH command (only active if allowed_ssh_cidrs and ssh_public_key are set)."
  value       = var.ssh_public_key != "" ? "ssh ubuntu@${aws_eip.conductor.public_ip}" : "SSH disabled — use ssm_session_command"
}

output "dns_instruction" {
  description = "DNS configuration instruction."
  value       = var.route53_zone_id != "" ? "Route 53 A record automatically created for ${var.domain} -> ${aws_eip.conductor.public_ip}" : "Create an A record: ${var.domain} -> ${aws_eip.conductor.public_ip}"
}
