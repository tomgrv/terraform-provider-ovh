package provider

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type zimbraAccount struct{ base }

func newZimbraAccount() resource.Resource { return &zimbraAccount{} }

type zimbraAccountModel struct {
	ID              types.String `tfsdk:"id"`
	PlatformID      types.String `tfsdk:"platform_id"`
	Email           types.String `tfsdk:"email"`
	SlotDomain      types.String `tfsdk:"slot_domain"`
	SlotID          types.String `tfsdk:"slot_id"`
	Offer           types.String `tfsdk:"offer"`
	DisplayName     types.String `tfsdk:"display_name"`
	FirstName       types.String `tfsdk:"first_name"`
	LastName        types.String `tfsdk:"last_name"`
	Password        types.String `tfsdk:"password"`
	PasswordVersion types.Int64  `tfsdk:"password_version"`
}

func (m zimbraAccountModel) path() string {
	return join(zimbraRoot, m.PlatformID.ValueString(), "account", m.ID.ValueString())
}

func (m zimbraAccountModel) settings() map[string]any {
	body := map[string]any{}
	for k, v := range map[string]types.String{"displayName": m.DisplayName, "firstName": m.FirstName, "lastName": m.LastName} {
		if s, ok := known(v); ok {
			body[k] = s
		}
	}
	return body
}

func (m *zimbraAccountModel) refresh(o zimbraObject) {
	s := o.CurrentState
	m.Email = types.StringValue(o.spec(s.Email, "email"))
	m.DisplayName = types.StringValue(o.spec(s.DisplayName, "displayName"))
	m.FirstName = types.StringValue(o.spec(s.FirstName, "firstName"))
	m.LastName = types.StringValue(o.spec(s.LastName, "lastName"))
	m.SlotID = types.StringValue(o.spec(s.SlotID, "slotId"))
	m.Offer = types.StringValue(o.spec(s.Offer, "offer"))
}

func (r *zimbraAccount) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_zimbra_account"
}

func (r *zimbraAccount) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Zimbra mailbox, on a free slot already paid for (nothing is ordered). Creating it adopts the mailbox if the address exists. " +
			"**Destroying or replacing it deletes the mailbox and its content**, and changing `email` replaces it. Import id: `platform_id|id`.",
		Attributes: map[string]schema.Attribute{
			"id":           stable("Account id."),
			"platform_id":  platformAttribute(),
			"email":        fixed("Mailbox address, on a domain of the platform."),
			"slot_domain":  optional("Take a free slot given with this domain (`domainPromotionLink`). Used at creation only."),
			"slot_id":      stable("Slot of the mailbox."),
			"offer":        kept("`STARTER` (default), `PRO` or `BUSINESS`. Used at creation only."),
			"display_name": kept("Display name."),
			"first_name":   kept("First name."),
			"last_name":    kept("Last name."),
			"password": schema.StringAttribute{
				Optional: true, Sensitive: true, WriteOnly: true,
				MarkdownDescription: "Required to create a mailbox, and sent again when `password_version` changes. An adopted mailbox keeps its password.",
			},
			"password_version": schema.Int64Attribute{Optional: true, MarkdownDescription: "Change it to send `password` again."},
		},
	}
}

func (r *zimbraAccount) password(ctx context.Context, config tfsdk.Config) (string, bool) {
	var v types.String
	if config.GetAttribute(ctx, path.Root("password"), &v).HasError() {
		return "", false
	}
	return known(v)
}

// create adopts the mailbox with this address, or creates it on a free slot.
func (r *zimbraAccount) create(ctx context.Context, m *zimbraAccountModel, password string) (string, error) {
	platform := m.PlatformID.ValueString()
	email := m.Email.ValueString()
	found, err := r.c.findZimbra(ctx, platform, "account", func(o zimbraObject) bool { return strings.EqualFold(o.spec(o.CurrentState.Email, "email"), email) })
	if err != nil {
		return "", err
	}
	if found != nil {
		if body := m.settings(); len(body) > 0 {
			err = r.c.putZimbra(ctx, join(zimbraRoot, platform, "account", found.ID), body)
		}
		return found.ID, err
	}
	if password == "" {
		return "", fmt.Errorf("password is required to create %s", email)
	}
	_, domain, err := splitEmail(email)
	if err != nil {
		return "", err
	}
	if err := r.c.readyDomain(ctx, platform, domain); err != nil {
		return "", err
	}
	r.c.allocation.Lock()
	defer r.c.allocation.Unlock()

	// A slot is read from the raw list: its fields differ from the other objects.
	slots, err := listV2[struct {
		ID           string `json:"id"`
		CurrentState struct {
			AccountID           string `json:"accountId"`
			DomainPromotionLink string `json:"domainPromotionLink"`
		} `json:"currentState"`
	}](ctx, r.c, join(zimbraRoot, platform, "slot"))
	if err != nil {
		return "", err
	}
	want, filtered := known(m.SlotDomain)
	for _, s := range slots {
		if s.CurrentState.AccountID != "" || (filtered && s.CurrentState.DomainPromotionLink != want) {
			continue
		}
		spec := m.settings()
		spec["email"], spec["slotId"], spec["password"], spec["forceChangePasswordAfterLogin"] = email, s.ID, password, false
		spec["offer"] = "STARTER"
		if offer, ok := known(m.Offer); ok {
			spec["offer"] = offer
		}
		var created zimbraObject
		err := r.c.call(ctx, http.MethodPost, join(zimbraRoot, platform, "account"), map[string]any{"targetSpec": spec}, &created)
		return created.ID, err
	}
	return "", fmt.Errorf("no free Zimbra slot for %s: order an account first", email)
}

func (r *zimbraAccount) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m zimbraAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	password, _ := r.password(ctx, req.Config)
	platform, err := r.c.platform(ctx, m.PlatformID.ValueString())
	var id string
	if err == nil {
		m.PlatformID = types.StringValue(platform)
		id, err = r.create(ctx, &m, password)
	}
	var o zimbraObject
	if err == nil {
		m.ID = types.StringValue(id)
		o, err = r.c.waitReady(ctx, m.path())
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot create the mailbox", err.Error())
		return
	}
	m.refresh(o)
	m.Password = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *zimbraAccount) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m zimbraAccountModel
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
		resp.Diagnostics.AddError("Cannot read the mailbox", err.Error())
		return
	}
	email := m.Email
	m.refresh(o)
	if strings.EqualFold(email.ValueString(), m.Email.ValueString()) {
		m.Email = email
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *zimbraAccount) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, old zimbraAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &old)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := m.settings()
	if password, ok := r.password(ctx, req.Config); ok && !m.PasswordVersion.Equal(old.PasswordVersion) {
		body["password"] = password
	}
	err := r.c.putZimbra(ctx, m.path(), body)
	var o zimbraObject
	if err == nil {
		o, err = r.c.waitReady(ctx, m.path())
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot update the mailbox", err.Error())
		return
	}
	email := m.Email
	m.refresh(o)
	m.Email, m.Password = email, types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *zimbraAccount) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m zimbraAccountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.deleteZimbra(ctx, m.path()); err != nil {
		resp.Diagnostics.AddError("Cannot delete the mailbox", err.Error())
	}
}

func (r *zimbraAccount) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "platform_id", "id")
}
