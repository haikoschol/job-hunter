data "digitalocean_domain" "application" {
  name = "zeropatience.net"
}

resource "digitalocean_record" "application" {
  for_each = {
    A    = digitalocean_droplet.postgres.ipv4_address
    AAAA = digitalocean_droplet.postgres.ipv6_address
  }

  domain = data.digitalocean_domain.application.name
  type   = each.key
  name   = "jh"
  value  = each.value
  ttl    = 300
}

resource "digitalocean_record" "pgconsole" {
  for_each = {
    A    = digitalocean_droplet.postgres.ipv4_address
    AAAA = digitalocean_droplet.postgres.ipv6_address
  }

  domain = data.digitalocean_domain.application.name
  type   = each.key
  name   = "pgconsole.jh"
  value  = each.value
  ttl    = 300
}
