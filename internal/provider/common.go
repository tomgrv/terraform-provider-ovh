package provider

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// base gives every resource its client.
type base struct{ c *client }

func (b *base) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client); ok {
		b.c = c
	}
}

func required(description string) schema.StringAttribute {
	return schema.StringAttribute{Required: true, MarkdownDescription: description}
}

// fixed is a required attribute that replaces the resource when it changes.
func fixed(description string) schema.StringAttribute {
	a := required(description)
	a.PlanModifiers = []planmodifier.String{stringplanmodifier.RequiresReplace()}
	return a
}

func optional(description string) schema.StringAttribute {
	return schema.StringAttribute{Optional: true, MarkdownDescription: description}
}

// kept is optional and keeps the value OVHcloud holds when the configuration says nothing.
func kept(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional: true, Computed: true, MarkdownDescription: description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

func computed(description string) schema.StringAttribute {
	return schema.StringAttribute{Computed: true, MarkdownDescription: description}
}

func stable(description string) schema.StringAttribute {
	a := computed(description)
	a.PlanModifiers = []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	return a
}

// known returns the value of a configured string, and false for a null or unknown one.
func known(v types.String) (string, bool) {
	return v.ValueString(), !v.IsNull() && !v.IsUnknown()
}

// importParts splits an import id "a|b|c" into the named attributes.
func importParts(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, names ...string) {
	parts := strings.Split(req.ID, "|")
	if len(parts) != len(names) {
		resp.Diagnostics.AddError("Invalid import id", "expected "+strings.Join(names, "|"))
		return
	}
	for i, name := range names {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(name), parts[i])...)
	}
}

// replaceIfConfigured replaces the resource only when the configuration changes the value.
var replaceIfConfigured = stringplanmodifier.RequiresReplaceIfConfigured()
