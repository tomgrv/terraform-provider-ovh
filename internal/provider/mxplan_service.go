package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type mxplanService struct{ c *client }

func newMXPlanService() datasource.DataSource { return &mxplanService{} }

type mxplanServiceModel struct {
	Domain      types.String `tfsdk:"domain"`
	ServiceName types.String `tfsdk:"service_name"`
	ServicePath types.String `tfsdk:"service_path"`
}

func (d *mxplanService) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client); ok {
		d.c = c
	}
}

func (d *mxplanService) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mxplan_service"
}

func (d *mxplanService) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The new-generation MX Plan that holds a domain.",
		Attributes: map[string]schema.Attribute{
			"domain":       schema.StringAttribute{Required: true, MarkdownDescription: "Mail domain."},
			"service_name": schema.StringAttribute{Computed: true, MarkdownDescription: "`mxplan-...`."},
			"service_path": schema.StringAttribute{Computed: true, MarkdownDescription: "Path the `ovhx_email_*` resources take."},
		},
	}
}

func (d *mxplanService) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m mxplanServiceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var services []string
	err := d.c.get(ctx, "/email/mxplan", &services)
	for _, s := range services {
		var there bool
		if there, err = d.c.listed(ctx, join("/email/mxplan", s, "domain"), m.Domain.ValueString()); err != nil {
			break
		}
		if there {
			m.ServiceName, m.ServicePath = types.StringValue(s), types.StringValue("/email/mxplan/"+s)
			resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
			return
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot list the MX Plans", err.Error())
		return
	}
	resp.Diagnostics.AddError("MX Plan not found", "no MX Plan service holds "+m.Domain.ValueString())
}
