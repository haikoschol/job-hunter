terraform {
  backend "s3" {
    bucket = "job-hunter-tf-state"
    key    = "terraform.tfstate"
    region = "auto"

    skip_credentials_validation = true
    skip_metadata_api_check     = true
    skip_region_validation      = true
    skip_requesting_account_id  = true
    skip_s3_checksum            = true
    use_path_style              = true

    endpoints = {
      s3 = "https://3bde9663ff67a408dea0e41ca85fd388.r2.cloudflarestorage.com"
    }
  }
}
