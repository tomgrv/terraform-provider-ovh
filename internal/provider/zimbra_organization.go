package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type zimbraOrganization struct{ base }

func newZimbraOrganization() resource.Resource { return &zimbraOrganization{} }

type zimbraOrganizationModel struct {
	ID         types.String `tfsdk:"id"`
	PlatformID types.String `tfsdk:"platform_id"`
	Name       types.String `tfsdk:"name"`
	Label      types.String `tfsdk:"label"`
}

const platformHelp = "Zimbra platform. Defaults to the only one of the account."

func platformAttribute() schema.StringAttribute {
	a := kept(platformHelp)
	a.PlanModifiers = append(a.PlanModifiers, replaceIfConfigured)
	return a
}

func (r *zimbraOrganization) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_zimbra_organization"
}

func (r *zimbraOrganization) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An organization of the Zimbra platform. Creating it adopts the one with the same label. Import id: `platform_id|id`.",
		Attributes: map[string]schema.Attribute{
			"id":          stable("Organization id."),
			"platform_id": platformAttribute(),
			"name":        required("Name."),
			"label":       required("Short label, unique on the platform."),
		},
	}
}

func (m zimbraOrganizationModel) path() string {
	return join(zimbraRoot, m.PlatformID.ValueString(), "organization", m.ID.ValueString())
}

func (r *zimbraOrganization) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m zimbraOrganizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	platform, err := r.c.platform(ctx, m.PlatformID.ValueString())
	var id string
	if err == nil {
		label := m.Label.ValueString()
		id, err = r.c.createZimbra(ctx, platform, "organization", map[string]any{"name": m.Name.ValueString(), "label": label},
			func(o zimbraObject) bool { return o.spec(o.CurrentState.Label, "label") == label })
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot create the organization", err.Error())
		return
	}
	m.ID, m.PlatformID = types.StringValue(id), types.StringValue(platform)
	// Saved before waiting, so that a slow creation is not forgotten.
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
	if _, err := r.c.waitReady(ctx, m.path()); err != nil {
		resp.Diagnostics.AddError("The organization is not ready", err.Error())
	}
}

func (r *zimbraOrganization) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m zimbraOrganizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var o zimbraObject
	err := r.c.get(ctx, m.path(), &o)
	if notFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read the organization", err.Error())
		return
	}
	m.Name = types.StringValue(o.spec(o.CurrentState.Name, "name"))
	m.Label = types.StringValue(o.spec(o.CurrentState.Label, "label"))
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *zimbraOrganization) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m zimbraOrganizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.c.putZimbra(ctx, m.path(), map[string]any{"name": m.Name.ValueString(), "label": m.Label.ValueString()})
	if err == nil {
		_, err = r.c.waitReady(ctx, m.path())
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot update the organization", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *zimbraOrganization) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m zimbraOrganizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.deleteZimbra(ctx, m.path()); err != nil {
		resp.Diagnostics.AddError("Cannot delete the organization", err.Error())
	}
}

func (r *zimbraOrganization) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "platform_id", "id")
}
