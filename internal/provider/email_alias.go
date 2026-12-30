package provider

import (
	"context"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type emailAlias struct{ base }

func newEmailAlias() resource.Resource { return &emailAlias{} }

type emailAliasModel struct {
	ServicePath types.String `tfsdk:"service_path"`
	Email       types.String `tfsdk:"email"`
	Alias       types.String `tfsdk:"alias"`
}

func (m emailAliasModel) account() string {
	return join(m.ServicePath.ValueString(), "account", m.Email.ValueString())
}

func (r *emailAlias) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_alias"
}

func (r *emailAlias) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An alias of an MX Plan or Exchange mailbox. Import id: `service_path|email|alias`.",
		Attributes: map[string]schema.Attribute{
			"service_path": fixed(servicePathHelp),
			"email":        fixed("Mailbox that receives."),
			"alias":        fixed("Additional address."),
		},
	}
}

func (r *emailAlias) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m emailAliasModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	there, err := r.c.listed(ctx, m.account()+"/alias", m.Alias.ValueString())
	if err == nil && !there {
		if err = r.c.call(ctx, http.MethodPost, m.account()+"/alias", map[string]string{"alias": m.Alias.ValueString()}, nil); err == nil {
			err = r.c.waitObject(ctx, m.account())
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot create the alias", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *emailAlias) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m emailAliasModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	there, err := r.c.listed(ctx, m.account()+"/alias", m.Alias.ValueString())
	if notFound(err) || (err == nil && !there) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read the alias", err.Error())
	}
}

// Update is never called: every attribute replaces the resource.
func (r *emailAlias) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {}

func (r *emailAlias) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m emailAliasModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	there, err := r.c.listed(ctx, m.account()+"/alias", m.Alias.ValueString())
	if err == nil && there {
		if err = r.c.call(ctx, http.MethodDelete, join(m.account()+"/alias", m.Alias.ValueString()), nil, nil); err == nil {
			err = r.c.waitObject(ctx, m.account())
		}
	}
	if err != nil && !notFound(err) {
		resp.Diagnostics.AddError("Cannot delete the alias", err.Error())
	}
}

func (r *emailAlias) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "service_path", "email", "alias")
}
