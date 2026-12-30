package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type zimbraDomain struct{ base }

func newZimbraDomain() resource.Resource { return &zimbraDomain{} }

type zimbraDomainModel struct {
	ID             types.String `tfsdk:"id"`
	PlatformID     types.String `tfsdk:"platform_id"`
	OrganizationID types.String `tfsdk:"organization_id"`
	Name           types.String `tfsdk:"name"`
	Status         types.String `tfsdk:"status"`
	OwnershipCNAME types.String `tfsdk:"ownership_cname"`
	ExpectedDNS    types.String `tfsdk:"expected_dns_config"`
}

func (m zimbraDomainModel) path() string {
	return join(zimbraRoot, m.PlatformID.ValueString(), "domain", m.ID.ValueString())
}

func (m *zimbraDomainModel) refresh(o zimbraObject) {
	m.Status = types.StringValue(o.ResourceStatus)
	m.OwnershipCNAME = types.StringValue(o.ownershipCNAME())
	m.ExpectedDNS = types.StringValue(string(o.CurrentState.ExpectedDNSConfig))
}

func (r *zimbraDomain) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_zimbra_domain"
}

func (r *zimbraDomain) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "A mail domain of the Zimbra platform. Creating it adopts an existing one. OVHcloud configures no DNS record: " +
			"publish `ownership_cname` (a CNAME to `ovh.com.`) within 48 hours, and the MX, SPF and DKIM records, with `ovh_domain_zone_record`. " +
			"The ownership check is asked for when the first `ovhx_zimbra_account` of the domain is created. Import id: `platform_id|id`.",
		Attributes: map[string]schema.Attribute{
			"id":                  stable("Domain id."),
			"platform_id":         platformAttribute(),
			"organization_id":     fixed("Organization that holds the domain."),
			"name":                fixed("Domain name."),
			"status":              computed("Resource status, `READY` once it takes mailboxes."),
			"ownership_cname":     computed("Name of the CNAME OVHcloud waits for, relative to the domain. Empty once `READY`."),
			"expected_dns_config": computed("JSON of the DNS records OVHcloud expects."),
		},
	}
}

func (r *zimbraDomain) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m zimbraDomainModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := m.Name.ValueString()
	platform, err := r.c.platform(ctx, m.PlatformID.ValueString())
	var id string
	if err == nil {
		id, err = r.c.createZimbra(ctx, platform, "domain", map[string]any{
			"name": name, "organizationId": m.OrganizationID.ValueString(),
			"autoConfigureAutodiscover": false, "autoConfigureDKIM": false, "autoConfigureMX": false, "autoConfigureSPF": false,
		}, func(o zimbraObject) bool { return strings.EqualFold(o.spec(o.CurrentState.Name, "name"), name) })
	}
	var o zimbraObject
	if err == nil {
		m.ID, m.PlatformID = types.StringValue(id), types.StringValue(platform)
		// The expected DNS records appear a moment after the creation.
		err = r.c.wait(ctx, "domain "+name, func() (bool, error) {
			o = zimbraObject{}
			err := r.c.get(ctx, m.path(), &o)
			return err == nil && (o.ResourceStatus == "READY" || o.ownershipCNAME() != ""), err
		})
	}
	if err != nil {
		resp.Diagnostics.AddError("Cannot create the domain", err.Error())
		return
	}
	m.refresh(o)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *zimbraDomain) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m zimbraDomainModel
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
		resp.Diagnostics.AddError("Cannot read the domain", err.Error())
		return
	}
	m.Name = types.StringValue(o.spec(o.CurrentState.Name, "name"))
	m.OrganizationID = types.StringValue(o.spec(o.CurrentState.OrganizationID, "organizationId"))
	m.refresh(o)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

// Update is never called: every configurable attribute replaces the resource.
func (r *zimbraDomain) Update(context.Context, resource.UpdateRequest, *resource.UpdateResponse) {}

func (r *zimbraDomain) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m zimbraDomainModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.deleteZimbra(ctx, m.path()); err != nil {
		resp.Diagnostics.AddError("Cannot delete the domain", err.Error())
	}
}

func (r *zimbraDomain) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importParts(ctx, req, resp, "platform_id", "id")
}
