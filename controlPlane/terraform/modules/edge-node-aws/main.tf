terraform {
  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = "~> 5.0"
    }
  }
}

locals {
  instance_type = var.cpu >= 4 ? "t3.large" : (var.cpu >= 2 ? "t3.medium" : "t3.small")
}

resource "aws_instance" "edge_node" {
  count         = var.node_count
  ami           = var.image
  instance_type = local.instance_type
  subnet_id     = var.subnet_id != "" ? var.subnet_id : null
  key_name      = var.ssh_key_name != "" ? var.ssh_key_name : null

  root_block_device {
    volume_size = var.disk_gb
    volume_type = "gp3"
  }

  tags = {
    Name      = "${var.base_name}-${count.index + 1}"
    ManagedBy = "aether-grid"
  }
}
