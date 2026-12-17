output "node_count" {
  value = var.node_count
}

output "node_ids" {
  value = aws_instance.edge_node[*].id
}

output "node_names" {
  value = [for i in range(var.node_count) : "${var.base_name}-${i + 1}"]
}

output "node_addresses" {
  value = aws_instance.edge_node[*].public_ip
}
