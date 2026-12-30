// Command terraform-provider-ovh serves the ovhx provider: the OVHcloud calls that ovh/ovh has no resource for.
package main

import (
	"context"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/tomgrv/terraform-provider-ovh/internal/provider"
)

//go:generate go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs@v0.25.0 generate --provider-name ovhx --rendered-provider-name OVHcloud-extras

var version = "dev" // set by goreleaser

func main() {
	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/tomgrv/ovh",
	})
	if err != nil {
		log.Fatal(err)
	}
}
