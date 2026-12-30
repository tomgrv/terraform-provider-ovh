package provider

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type emailObject struct{ base }

func newEmailObject() resource.Resource { return &emailObject{} }

type emailObjectModel struct {
	ServicePath types.String `tfsdk:"service_path"`
	Collection  types.String `tfsdk:"collection"`
	Email       types.String `tfsdk:"email"`
	Settings    types.String `tfsdk:"settings"`
}

// objectKeys maps a collection to the body field that holds the address at creation.
var objectKeys = map[string]string{"sharedAccount": "sharedEmailAddress", "mailingList": "mailingListAddress", "resourceAccount": "resourceEmailAddress"}

func (m emailObjectModel) path() string {
	return join(m.ServicePath.ValueString(), m.Collection.ValueString(), m.Email.ValueString())
}

func (r *emailObject) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_object"
}

func (r *emailObject) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	collection := fixed("`sharedAccount`, `mailingList` or `resourceAccount`.")
	collection.Validators = []validator.String{stringvalidator.OneOf("sharedAccount", "mailingList", "resourceAccount")}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A shared mailbox, mailing list or resource of an Exchange service. Creating it adopts an existing one. " +
			"**Destroying it deletes the object and its content.** Import id: `service_path|collection|email`; " +
			"the first apply after an import sends `settings` again.",
		Attributes: map[string]schema.Attribute{
			"service_path": fixed(servicePathHelp),
			"collection":   collection,
			"email":        fixed("Address of the object."),
			"settings":     required("JSON object of the API fields, for example `jsonencode({displayName = \"Sales\", quota = 1024})`."),
		},
	}
}

func (r *emailObject) apply(ctx context.Context, m emailObjectModel) error {
	var body map[string]any
	if err := json.Unmarshal([]byte(m.Settings.ValueString()), &body); err != nil {
		return err
	}
	all := join(m.ServicePath.ValueString(), m.Collection.ValueString())
	there, err := r.c.listed(ctx, all, m.Email.ValueString())
	if err != nil {
		return err
	}
	if there {
		err = r.c.call(ctx, http.MethodPut, m.path(), body, nil)
	} else {
		body[objectKeys[m.Collection.ValueString()]] = m.Email.ValueString()
		err = r.c.call(ctx, http.MethodPost, all, body, nil)
	}
	if err != nil {
		return err
	}
	return r.c.waitObject(ctx, m.path())
}

func (r *emailObject) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m emailObjectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, m); err != nil {
		resp.Diagnostics.AddError("Cannot create the object", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *emailObject) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m emailObjectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var remote map[string]any
	err := r.c.get(ctx, m.path(), &remote)
	if notFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err == nil && !m.Settings.IsNull() {
		var s string
		// go-ovh decodes numbers as json.Number: normalise to what encoding/json gives for the configuration.
		var normal map[string]any
		var raw []byte
		if raw, err = json.Marshal(remote); err == nil {
			err = json.Unmarshal(raw, &normal)
		}
		if err == nil {
			s, err = drifted(m.Settings.ValueString(), normal)
			m.Settings = types.StringValue(s)
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read the object", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *emailObject) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m emailObjectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, m); err != nil {
		resp.Diagnostics.AddError("Cannot update the object", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *emailObject) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m emailObjectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.deleteObject(ctx, m.ServicePath.ValueString(), m.Collection.ValueString(), m.Email.ValueString()); err != nil {
		resp.Diagnostics.AddError("Cannot delete the object", err.Error())
	}
}

func (r *emailObject) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "service_path", "collection", "email")
}
