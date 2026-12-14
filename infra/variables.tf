variable "region" {
  description = "DigitalOcean region for the Droplet; defaults to Frankfurt."
  type        = string
  nullable    = false
  default     = "fra1"

  validation {
    condition     = length(trimspace(var.region)) > 0
    error_message = "Choose a DigitalOcean region for the Droplet."
  }
}

variable "ssh_key_ids" {
  description = "IDs of existing DigitalOcean SSH keys whose owners need access to the Droplet."
  type        = set(number)
  nullable    = false
  default     = [59771226, 704284]

  validation {
    condition = length(var.ssh_key_ids) > 0 && alltrue([
      for key_id in var.ssh_key_ids : key_id > 0 && key_id == floor(key_id)
    ])
    error_message = "Provide at least one existing DigitalOcean SSH key ID as a positive integer."
  }
}
