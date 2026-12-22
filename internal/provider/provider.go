// Package provider is the Excubio provider: a tenant's objects of the
// Excubio cloud (teams, members, rotations, hubs) through the cloud API
// with an API token.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

// Environment variables that stand in for the provider's arguments.
const (
	EnvEndpoint = "EXCUBIO_ENDPOINT"
	EnvToken    = "EXCUBIO_TOKEN"
	EnvCACert   = "EXCUBIO_CA_CERT"
)

type excubioProvider struct {
	version string
}

// New returns the provider of a version.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &excubioProvider{version: version} }
}

type providerModel struct {
	Endpoint   types.String `tfsdk:"endpoint"`
	Token      types.String `tfsdk:"token"`
	CACertFile types.String `tfsdk:"ca_cert_file"`
}

func (p *excubioProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "excubio"
	resp.Version = p.version
}

func (p *excubioProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A tenant's objects in the Excubio cloud: teams, their members, rotations and hubs.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "The tenant's URL, https://<tenant>.<cloud host>; default $" + EnvEndpoint + ".",
			},
			"token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "A service-account token of the cloud (exk_…) with the scope config; default $" + EnvToken + ".",
			},
			"ca_cert_file": schema.StringAttribute{
				Optional:    true,
				Description: "Optional path to a PEM CA certificate bundle appended to system roots for self-hosted deployments; default $" + EnvCACert + ".",
			},
		},
	}
}

func (p *excubioProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var m providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if m.Endpoint.IsUnknown() || m.Token.IsUnknown() || m.CACertFile.IsUnknown() {
		resp.Diagnostics.AddError("Unknown provider configuration", "endpoint, token and ca_cert_file must be known when the plan is made.")
		return
	}
	endpoint, token, caCertFile := os.Getenv(EnvEndpoint), os.Getenv(EnvToken), os.Getenv(EnvCACert)
	if !m.Endpoint.IsNull() {
		endpoint = m.Endpoint.ValueString()
	}
	if !m.Token.IsNull() {
		token = m.Token.ValueString()
	}
	if !m.CACertFile.IsNull() {
		caCertFile = m.CACertFile.ValueString()
	}
	if endpoint == "" {
		resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "No endpoint", "Set endpoint or $"+EnvEndpoint+" to the tenant's URL.")
	}
	if token == "" {
		resp.Diagnostics.AddAttributeError(path.Root("token"), "No token", "Set token or $"+EnvToken+" to an API token of the cloud.")
	}
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := client.NewWithCA(endpoint, token, "terraform-provider-excubio/"+p.version, caCertFile)
	if err != nil {
		resp.Diagnostics.AddError("Invalid provider configuration", err.Error())
		return
	}
	resp.ResourceData = c
	resp.DataSourceData = c
}

func (p *excubioProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{newTeamResource, newTeamMembersResource, newRotationResource, newHubResource}
}

func (p *excubioProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{newPersonDataSource, newTenantDataSource}
}
