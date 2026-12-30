package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type emailPermission struct{ base }

func newEmailPermission() resource.Resource { return &emailPermission{} }

type emailPermissionModel struct {
	ServicePath  types.String `tfsdk:"service_path"`
	Collection   types.String `tfsdk:"collection"`
	Address      types.String `tfsdk:"address"`
	Relation     types.String `tfsdk:"relation"`
	AccountEmail types.String `tfsdk:"account_email"`
	AccountID    types.Int64  `tfsdk:"account_id"`
}

func (m emailPermissionModel) object() string {
	return join(m.ServicePath.ValueString(), m.Collection.ValueString(), m.Address.ValueString())
}

func (r *emailPermission) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_permission"
}

func (r *emailPermission) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	relation := fixed("`fullAccess`, `sendAs` or `member/account` (mailing list member).")
	relation.Validators = []validator.String{stringvalidator.OneOf("fullAccess", "sendAs", "member/account")}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A right of an account on a mailbox, shared mailbox or mailing list, or a membership. " +
			"OVHcloud stores the account id, so a renamed person keeps the right.",
		Attributes: map[string]schema.Attribute{
			"service_path":  fixed(servicePathHelp),
			"collection":    fixed("`account`, `sharedAccount` or `mailingList`."),
			"address":       fixed("Object the right is on."),
			"relation":      relation,
			"account_email": required("Account that gets the right."),
			"account_id":    schema.Int64Attribute{Computed: true, MarkdownDescription: "OVHcloud id of the account."},
		},
	}
}

func (r *emailPermission) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m emailPermissionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := r.c.accountID(ctx, m.ServicePath.ValueString(), m.AccountEmail.ValueString())
	if err == nil {
		err = r.c.grant(ctx, m.object(), m.Relation.ValueString(), id)
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot grant", err.Error())
		return
	}
	m.AccountID = types.Int64Value(id)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *emailPermission) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m emailPermissionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	ok, err := r.c.granted(ctx, m.object()+"/"+m.Relation.ValueString(), m.AccountID.ValueInt64())
	if notFound(err) || (err == nil && !ok) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read the right", err.Error())
	}
}

func (r *emailPermission) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, old emailPermissionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := r.c.accountID(ctx, m.ServicePath.ValueString(), m.AccountEmail.ValueString())
	if err == nil && id != old.AccountID.ValueInt64() {
		if err = r.c.grant(ctx, m.object(), m.Relation.ValueString(), id); err == nil {
			err = r.c.revoke(ctx, m.object(), m.Relation.ValueString(), old.AccountID.ValueInt64())
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot change the right", err.Error())
		return
	}
	m.AccountID = types.Int64Value(id)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *emailPermission) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m emailPermissionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.revoke(ctx, m.object(), m.Relation.ValueString(), m.AccountID.ValueInt64()); err != nil {
		resp.Diagnostics.AddError("Cannot revoke", err.Error())
	}
}
