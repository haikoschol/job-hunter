data "digitalocean_image" "ubuntu_lts" {
  slug = "ubuntu-26-04-x64"
}

data "digitalocean_region" "selected" {
  slug = var.region
}

resource "digitalocean_droplet" "postgres" {
  name      = "job-hunter-postgres"
  region    = var.region
  size      = "s-1vcpu-1gb"
  image     = data.digitalocean_image.ubuntu_lts.slug
  ipv6      = true
  ssh_keys  = [for key_id in var.ssh_key_ids : tostring(key_id)]
  user_data = file("${path.module}/cloud-init.yaml")

  lifecycle {
    precondition {
      condition = (
        data.digitalocean_region.selected.available &&
        contains(data.digitalocean_region.selected.sizes, "s-1vcpu-1gb")
      )
      error_message = "The selected region must be available and offer the s-1vcpu-1gb Droplet size."
    }

    precondition {
      condition     = contains(data.digitalocean_image.ubuntu_lts.regions, var.region)
      error_message = "Ubuntu 26.04 LTS must be available in the selected region."
    }
  }
}

resource "digitalocean_project_resources" "job_hunter" {
  project   = "bd4720f3-6687-43aa-8b01-02e911fc491e"
  resources = [digitalocean_droplet.postgres.urn]
}
