terraform {
  required_providers {
    libvirt = {
      source  = "dmacvicar/libvirt"
      version = "~> 0.8"
    }
  }
}

resource "libvirt_volume" "edge_disk" {
  count  = var.node_count
  name   = "${var.base_name}-${count.index + 1}.qcow2"
  pool   = var.pool
  source = var.image
  format = "qcow2"
}

resource "libvirt_domain" "edge_node" {
  count  = var.node_count
  name   = "${var.base_name}-${count.index + 1}"
  vcpu   = var.cpu
  memory = var.memory_mb

  disk {
    volume_id = libvirt_volume.edge_disk[count.index].id
  }

  network_interface {
    network_name   = var.network_name
    wait_for_lease = true
  }
}
