output "node_count" {
  value = var.node_count
}

output "node_ids" {
  value = libvirt_domain.edge_node[*].id
}

output "node_names" {
  value = libvirt_domain.edge_node[*].name
}

output "node_addresses" {
  value = [for d in libvirt_domain.edge_node : try(d.network_interface[0].addresses[0], "")]
}
