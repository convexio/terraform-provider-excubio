terraform {
  required_providers {
    excubio = {
      source = "convexio/excubio"
    }
  }
}

# The tenant's URL and a service-account token with the scope config come
# from EXCUBIO_ENDPOINT and EXCUBIO_TOKEN.
provider "excubio" {}
