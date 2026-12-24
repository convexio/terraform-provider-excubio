// Package provider manages Excubio Cloud and Hub objects through their respective APIs.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

// Environment variables that stand in for the provider's arguments.
const (
	EnvEndpoint    = "EXCUBIO_ENDPOINT"
	EnvToken       = "EXCUBIO_TOKEN"
	EnvHubEndpoint = "EXCUBIO_HUB_ENDPOINT"
	EnvHubToken    = "EXCUBIO_HUB_TOKEN"
	EnvCACert      = "EXCUBIO_CA_CERT"
)

type excubioProvider struct {
	version string
}

// New returns the provider of a version.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &excubioProvider{version: version} }
}

type providerModel struct {
	Endpoint    types.String `tfsdk:"endpoint"`
	Token       types.String `tfsdk:"token"`
	HubEndpoint types.String `tfsdk:"hub_endpoint"`
	HubToken    types.String `tfsdk:"hub_token"`
	CACertFile  types.String `tfsdk:"ca_cert_file"`
}

func (p *excubioProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "excubio"
	resp.Version = p.version
}

func (p *excubioProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Manage Cloud tenant configuration, Hub service accounts, role bindings and ephemeral tokens.",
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
			"hub_endpoint": schema.StringAttribute{
				Optional:    true,
				Description: "Hub management URL. Defaults to $" + EnvHubEndpoint + ".",
			},
			"hub_token": schema.StringAttribute{
				Optional:    true,
				Sensitive:   true,
				Description: "API token with the Hub admin role. Defaults to $" + EnvHubToken + ".",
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
	if m.Endpoint.IsUnknown() || m.Token.IsUnknown() || m.HubEndpoint.IsUnknown() || m.HubToken.IsUnknown() || m.CACertFile.IsUnknown() {
		resp.Diagnostics.AddError("Unknown provider configuration", "API endpoints, tokens and ca_cert_file must be known when the plan is made.")
		return
	}
	value := func(v types.String, env string) string {
		if v.IsNull() {
			return os.Getenv(env)
		}
		return v.ValueString()
	}
	ca := value(m.CACertFile, EnvCACert)
	connect := func(prefix, endpoint, token string) *client.Client {
		if endpoint == "" && token == "" {
			return nil
		}
		if endpoint == "" || token == "" {
			resp.Diagnostics.AddError("Incomplete provider configuration", "Set both "+prefix+"endpoint and "+prefix+"token.")
			return nil
		}
		c, err := client.NewWithCA(endpoint, token, "terraform-provider-excubio/"+p.version, ca)
		if err != nil {
			resp.Diagnostics.AddError("Invalid provider configuration for "+prefix+"endpoint and "+prefix+"token", err.Error())
		}
		return c
	}
	clients := apiClients{
		cloud: connect("", value(m.Endpoint, EnvEndpoint), value(m.Token, EnvToken)),
		hub:   connect("hub_", value(m.HubEndpoint, EnvHubEndpoint), value(m.HubToken, EnvHubToken)),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if clients.cloud == nil && clients.hub == nil {
		resp.Diagnostics.AddError("Missing provider configuration", "Set endpoint and token for Cloud or hub_endpoint and hub_token for a Hub.")
		return
	}
	resp.ResourceData = clients
	resp.EphemeralResourceData = clients
	resp.DataSourceData = clients
}

type apiClients struct {
	cloud, hub *client.Client
}

func (p *excubioProvider) Resources(_ context.Context) []func() resource.Resource {
	return []func() resource.Resource{newTeamResource, newTeamMembersResource, newRotationResource, newHubResource, newServiceAccountResource, newRoleBindingResource, newServiceAccountTokenResource}
}

func (p *excubioProvider) EphemeralResources(_ context.Context) []func() ephemeral.EphemeralResource {
	return []func() ephemeral.EphemeralResource{newServiceAccountToken}
}

func (p *excubioProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{newPersonDataSource, newTenantDataSource}
}
