// terraform-provider-excubio manages a tenant's objects of the Excubio
// cloud with OpenTofu or Terraform (README.md).
package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"

	"github.com/convexio/terraform-provider-excubio/internal/provider"
)

// version is set at build time (-ldflags "-X main.version=…").
var version = "dev"

// Address is the provider's source address. A mirror or registry that
// serves it under another host or namespace changes it here and in the
// build (packaging/build-terraform-provider).
const Address = "registry.opentofu.org/convexio/excubio"

func main() {
	debug := flag.Bool("debug", false, "run with support for debuggers (TF_REATTACH_PROVIDERS)")
	flag.Parse()
	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{Address: Address, Debug: *debug})
	if err != nil {
		log.Fatal(err)
	}
}
