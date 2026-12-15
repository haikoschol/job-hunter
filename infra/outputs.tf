output "droplet_id" {
  description = "ID of the PostgreSQL Droplet."
  value       = digitalocean_droplet.postgres.id
}

output "droplet_ipv4_address" {
  description = "Public IPv4 address of the PostgreSQL Droplet."
  value       = digitalocean_droplet.postgres.ipv4_address
}

output "droplet_ipv6_address" {
  description = "Public IPv6 address of the PostgreSQL Droplet."
  value       = digitalocean_droplet.postgres.ipv6_address
}
