variable "node_count" {
  type = number
}

variable "cpu" {
  type = number
}

variable "memory_mb" {
  type = number
}

variable "disk_gb" {
  type = number
}

variable "image" {
  description = "AMI ID for the edge node"
  type        = string
}

variable "base_name" {
  type = string
}

variable "output_dir" {
  type    = string
  default = ""
}

variable "subnet_id" {
  type    = string
  default = ""
}

variable "ssh_key_name" {
  type    = string
  default = ""
}
