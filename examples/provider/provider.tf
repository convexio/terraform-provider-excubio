terraform {
  required_providers {
    excubio = {
      source = "convexio/excubio"
    }
  }
}

# Or EXCUBIO_ENDPOINT and EXCUBIO_TOKEN.
provider "excubio" {
  endpoint = "https://acme.excubio.example"
  token    = var.excubio_token
}

variable "excubio_token" {
  description = "A service-account token with the scope config"
  type        = string
  sensitive   = true
}
