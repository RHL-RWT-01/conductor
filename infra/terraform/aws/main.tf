data "aws_availability_zones" "available" {
  state = "available"
}

data "aws_ami" "ubuntu_2404" {
  most_recent = true
  owners      = ["099720109477"] # Canonical

  filter {
    name   = "name"
    values = ["ubuntu/images/hvm-ssd-gp3/ubuntu-noble-24.04-amd64-server-*"]
  }

  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }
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

# --- Isolated VPC & Public Networking ---

resource "aws_vpc" "this" {
  cidr_block           = var.vpc_cidr
  enable_dns_hostnames = true
  enable_dns_support   = true

  tags = {
    Name = "${var.name_prefix}-vpc"
  }
}

resource "aws_internet_gateway" "this" {
  vpc_id = aws_vpc.this.id

  tags = {
    Name = "${var.name_prefix}-igw"
  }
}

resource "aws_subnet" "public" {
  vpc_id                  = aws_vpc.this.id
  cidr_block              = var.public_subnet_cidr
  availability_zone       = data.aws_availability_zones.available.names[0]
  map_public_ip_on_launch = true

  tags = {
    Name = "${var.name_prefix}-public-subnet"
  }
}

resource "aws_route_table" "public" {
  vpc_id = aws_vpc.this.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.this.id
  }

  tags = {
    Name = "${var.name_prefix}-public-rt"
  }
}

resource "aws_route_table_association" "public" {
  subnet_id      = aws_subnet.public.id
  route_table_id = aws_route_table.public.id
}

# --- Security Group (HTTPS/HTTP + Optional Restricted SSH) ---

resource "aws_security_group" "conductor" {
  name        = "${var.name_prefix}-sg"
  description = "Allow HTTP/HTTPS for Caddy auto-TLS & webhooks, plus optional restricted SSH."
  vpc_id      = aws_vpc.this.id

  ingress {
    description      = "HTTP (ACME HTTP-01 challenge + HTTPS redirect)"
    from_port        = 80
    to_port          = 80
    protocol         = "tcp"
    cidr_blocks      = ["0.0.0.0/0"]
    ipv6_cidr_blocks = ["::/0"]
  }

  ingress {
    description      = "HTTPS (Dashboard, Bearer-protected API, HMAC Webhooks)"
    from_port        = 443
    to_port          = 443
    protocol         = "tcp"
    cidr_blocks      = ["0.0.0.0/0"]
    ipv6_cidr_blocks = ["::/0"]
  }

  dynamic "ingress" {
    for_each = length(var.allowed_ssh_cidrs) > 0 ? [1] : []
    content {
      description = "Restricted SSH administration"
      from_port   = 22
      to_port     = 22
      protocol    = "tcp"
      cidr_blocks = var.allowed_ssh_cidrs
    }
  }

  egress {
    description      = "Allow outbound HTTPS, Git, Docker pulls, and Anthropic API"
    from_port        = 0
    to_port          = 0
    protocol         = "-1"
    cidr_blocks      = ["0.0.0.0/0"]
    ipv6_cidr_blocks = ["::/0"]
  }

  tags = {
    Name = "${var.name_prefix}-sg"
  }
}

# --- IAM Role for Keyless AWS SSM Session Manager ---

resource "aws_iam_role" "ec2" {
  name = "${var.name_prefix}-ec2-role"

  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Action = "sts:AssumeRole"
        Effect = "Allow"
        Principal = {
          Service = "ec2.amazonaws.com"
        }
      }
    ]
  })
}

resource "aws_iam_role_policy_attachment" "ssm" {
  role       = aws_iam_role.ec2.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_instance_profile" "ec2" {
  name = "${var.name_prefix}-instance-profile"
  role = aws_iam_role.ec2.name
}

resource "aws_key_pair" "this" {
  count      = var.ssh_public_key != "" ? 1 : 0
  key_name   = "${var.name_prefix}-key"
  public_key = var.ssh_public_key
}

# --- Conductor Compute Host ---

resource "aws_instance" "conductor" {
  ami                         = data.aws_ami.ubuntu_2404.id
  instance_type               = var.instance_type
  subnet_id                   = aws_subnet.public.id
  vpc_security_group_ids      = [aws_security_group.conductor.id]
  iam_instance_profile        = aws_iam_instance_profile.ec2.name
  key_name                    = var.ssh_public_key != "" ? aws_key_pair.this[0].key_name : null
  user_data_replace_on_change = false

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required" # Enforce IMDSv2
    http_put_response_hop_limit = 1
  }

  root_block_device {
    volume_type           = "gp3"
    volume_size           = var.root_volume_size_gb
    encrypted             = true
    delete_on_termination = true
  }

  user_data = templatefile("${path.module}/templates/cloud-init.sh.tftpl", {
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

  tags = {
    Name = "${var.name_prefix}-host"
  }
}

resource "aws_eip" "conductor" {
  domain = "vpc"

  tags = {
    Name = "${var.name_prefix}-eip"
  }
}

resource "aws_eip_association" "conductor" {
  instance_id   = aws_instance.conductor.id
  allocation_id = aws_eip.conductor.id
}

# --- Optional Route 53 DNS A Record ---

resource "aws_route53_record" "conductor" {
  count   = var.route53_zone_id != "" ? 1 : 0
  zone_id = var.route53_zone_id
  name    = var.domain
  type    = "A"
  ttl     = 300
  records = [aws_eip.conductor.public_ip]
}
