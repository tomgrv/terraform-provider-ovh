package provider

import (
	"context"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type emailAccount struct{ base }

func newEmailAccount() resource.Resource { return &emailAccount{} }

type emailAccountModel struct {
	ServicePath     types.String `tfsdk:"service_path"`
	Email           types.String `tfsdk:"email"`
	DisplayName     types.String `tfsdk:"display_name"`
	FirstName       types.String `tfsdk:"first_name"`
	LastName        types.String `tfsdk:"last_name"`
	JobDepartment   types.String `tfsdk:"job_department"`
	Password        types.String `tfsdk:"password"`
	PasswordVersion types.Int64  `tfsdk:"password_version"`
}

func (m emailAccountModel) path() string {
	return join(m.ServicePath.ValueString(), "account", m.Email.ValueString())
}

func (m emailAccountModel) settings() map[string]any {
	body := map[string]any{}
	for k, v := range map[string]types.String{"displayName": m.DisplayName, "firstName": m.FirstName, "lastName": m.LastName, "jobDepartment": m.JobDepartment} {
		if s, ok := known(v); ok {
			body[k] = s
		}
	}
	return body
}

func (r *emailAccount) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_account"
}

func (r *emailAccount) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A mailbox of a new-generation MX Plan or of an Exchange service. Creating it adopts the mailbox if the address exists, " +
			"otherwise configures a free account already paid for (nothing is ordered). Changing `email` renames the mailbox and keeps its content. " +
			"**Destroying it deletes the mailbox and its content.** Import id: `service_path|email`.",
		Attributes: map[string]schema.Attribute{
			"service_path":   fixed(servicePathHelp),
			"email":          required("Mailbox address."),
			"display_name":   kept("Display name."),
			"first_name":     kept("First name."),
			"last_name":      kept("Last name."),
			"job_department": kept("Department (Exchange only)."),
			"password": schema.StringAttribute{
				Optional: true, Sensitive: true, WriteOnly: true,
				MarkdownDescription: "Set on a free account, and again when `password_version` changes. An adopted mailbox keeps its password.",
			},
			"password_version": schema.Int64Attribute{Optional: true, MarkdownDescription: "Change it to send `password` again."},
		},
	}
}

// refresh copies what OVHcloud holds into the model.
func (m *emailAccountModel) refresh(s emailState) {
	for _, f := range []struct {
		to   *types.String
		from *string
	}{{&m.DisplayName, s.DisplayName}, {&m.FirstName, s.FirstName}, {&m.LastName, s.LastName}, {&m.JobDepartment, s.JobDepartment}} {
		*f.to = types.StringPointerValue(f.from)
	}
}

func (r *emailAccount) password(ctx context.Context, config tfsdk.Config) (string, bool) {
	var v types.String
	if config.GetAttribute(ctx, path.Root("password"), &v).HasError() {
		return "", false
	}
	return known(v)
}

func (r *emailAccount) setPassword(ctx context.Context, m emailAccountModel, password string) error {
	return r.c.call(ctx, http.MethodPost, m.path()+"/changePassword", map[string]string{"password": password}, nil)
}

// takeFree gives the address to the first unconfigured account of the service.
func (r *emailAccount) takeFree(ctx context.Context, m emailAccountModel, accounts []string) (bool, error) {
	login, domain, err := splitEmail(m.Email.ValueString())
	if err != nil {
		return false, err
	}
	for _, a := range accounts {
		p := join(m.ServicePath.ValueString(), "account", a)
		var s emailState
		if err := r.c.get(ctx, p, &s); err != nil {
			return false, err
		}
		if s.Configured == nil || *s.Configured {
			continue
		}
		body := m.settings()
		body["login"], body["domain"] = login, domain
		if err := r.c.call(ctx, http.MethodPut, p, body, nil); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func (r *emailAccount) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m emailAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	password, hasPassword := r.password(ctx, req.Config)
	r.c.allocation.Lock()
	defer r.c.allocation.Unlock()

	var accounts []string
	err := r.c.get(ctx, join(m.ServicePath.ValueString(), "account"), &accounts)
	adopt := containsFold(accounts, m.Email.ValueString())
	if err == nil && adopt {
		if body := m.settings(); len(body) > 0 {
			err = r.c.call(ctx, http.MethodPut, m.path(), body, nil)
		}
		if hasPassword {
			resp.Diagnostics.AddWarning("Mailbox adopted", m.Email.ValueString()+" already existed: its password is unchanged. Change password_version to replace it.")
		}
	} else if err == nil {
		var taken bool
		if taken, err = r.takeFree(ctx, m, accounts); err == nil && !taken {
			resp.Diagnostics.AddError("No free account", "no free account left in "+m.ServicePath.ValueString()+": order one first")
			return
		}
	}
	if err == nil {
		err = r.c.waitObject(ctx, m.path())
	}
	if err == nil && !adopt && hasPassword {
		err = r.setPassword(ctx, m, password)
	}
	var s emailState
	if err == nil {
		err = r.c.get(ctx, m.path(), &s)
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot create the mailbox", err.Error())
		return
	}
	m.refresh(s)
	m.Password = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *emailAccount) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m emailAccountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var s emailState
	err := r.c.get(ctx, m.path(), &s)
	if notFound(err) || (err == nil && s.Configured != nil && !*s.Configured) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot read the mailbox", err.Error())
		return
	}
	m.refresh(s)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *emailAccount) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, old emailAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := m.settings()
	if !m.Email.Equal(old.Email) {
		login, domain, err := splitEmail(m.Email.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("Invalid address", err.Error())
			return
		}
		body["login"], body["domain"] = login, domain
	}
	var err error
	if len(body) > 0 {
		err = r.c.call(ctx, http.MethodPut, old.path(), body, nil)
	}
	if err == nil {
		err = r.c.waitObject(ctx, m.path())
	}
	if password, ok := r.password(ctx, req.Config); err == nil && ok && !m.PasswordVersion.Equal(old.PasswordVersion) {
		err = r.setPassword(ctx, m, password)
	}
	var s emailState
	if err == nil {
		err = r.c.get(ctx, m.path(), &s)
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot update the mailbox", err.Error())
		return
	}
	m.refresh(s)
	m.Password = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *emailAccount) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m emailAccountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.deleteObject(ctx, m.ServicePath.ValueString(), "account", m.Email.ValueString()); err != nil {
		resp.Diagnostics.AddError("Cannot delete the mailbox", err.Error())
	}
}

func (r *emailAccount) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "service_path", "email")
}
