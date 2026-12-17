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
  description = "Path or URL to the base cloud qcow2 image"
  type        = string
}

variable "base_name" {
  type = string
}

variable "output_dir" {
  type    = string
  default = ""
}

variable "pool" {
  type    = string
  default = "default"
}

variable "network_name" {
  type    = string
  default = "default"
}
