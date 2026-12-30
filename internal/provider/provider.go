// Package provider implements the ovhx Terraform provider.
package provider

import (
	"context"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/ovh/go-ovh/ovh"
)

type ovhxProvider struct {
	version string
	poll    time.Duration
}

// New returns the provider factory.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &ovhxProvider{version: version, poll: 10 * time.Second} }
}

type providerModel struct {
	Endpoint          types.String `tfsdk:"endpoint"`
	ApplicationKey    types.String `tfsdk:"application_key"`
	ApplicationSecret types.String `tfsdk:"application_secret"`
	ConsumerKey       types.String `tfsdk:"consumer_key"`
	ClientID          types.String `tfsdk:"client_id"`
	ClientSecret      types.String `tfsdk:"client_secret"`
}

func (p *ovhxProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "ovhx"
	resp.Version = p.version
}

func (p *ovhxProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	str := func(description string, sensitive bool) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Sensitive: sensitive, MarkdownDescription: description}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "OVHcloud API calls that the official `ovh/ovh` provider has no resource for. " +
			"It takes the same credentials and environment variables (`OVH_*`, `ovh.conf`) as the official provider.",
		Attributes: map[string]schema.Attribute{
			"endpoint":           str("API endpoint, for example `ovh-eu`. Defaults to `OVH_ENDPOINT`.", false),
			"application_key":    str("Defaults to `OVH_APPLICATION_KEY`.", true),
			"application_secret": str("Defaults to `OVH_APPLICATION_SECRET`.", true),
			"consumer_key":       str("Defaults to `OVH_CONSUMER_KEY`.", true),
			"client_id":          str("OAuth2 client ID. Defaults to `OVH_CLIENT_ID`.", true),
			"client_secret":      str("OAuth2 client secret. Defaults to `OVH_CLIENT_SECRET`.", true),
		},
	}
}

func (p *ovhxProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var m providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var api *ovh.Client
	var err error
	if m.ClientID.ValueString() != "" {
		api, err = ovh.NewOAuth2Client(m.Endpoint.ValueString(), m.ClientID.ValueString(), m.ClientSecret.ValueString())
	} else {
		api, err = ovh.NewClient(m.Endpoint.ValueString(), m.ApplicationKey.ValueString(), m.ApplicationSecret.ValueString(), m.ConsumerKey.ValueString())
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot configure the OVHcloud client", err.Error())
		return
	}
	api.UserAgent = "terraform-provider-ovhx/" + p.version
	c := &client{api: api, poll: p.poll}
	resp.ResourceData, resp.DataSourceData = c, c
}

func (p *ovhxProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newEmailAccount, newEmailObject, newEmailAlias, newEmailPermission,
		newZimbraOrganization, newZimbraDomain, newZimbraAccount, newAPICall,
	}
}

func (p *ovhxProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{newMXPlanService, newAPICallData}
}
