package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// raw sends a call with a JSON body given as text, and returns the JSON answer as text.
func (c *client) raw(ctx context.Context, method, path, body string) (string, error) {
	var in any
	if body != "" {
		if !json.Valid([]byte(body)) {
			return "", fmt.Errorf("body is not valid JSON")
		}
		in = json.RawMessage(body)
	}
	var out json.RawMessage
	if err := c.call(ctx, method, path, in, &out); err != nil {
		return "", err
	}
	return string(out), nil
}

type apiCall struct{ base }

func newAPICall() resource.Resource { return &apiCall{} }

type apiCallModel struct {
	Method           types.String `tfsdk:"method"`
	Path             types.String `tfsdk:"path"`
	Body             types.String `tfsdk:"body"`
	DestroyMethod    types.String `tfsdk:"destroy_method"`
	DestroyPath      types.String `tfsdk:"destroy_path"`
	DestroyBody      types.String `tfsdk:"destroy_body"`
	AllowDestructive types.Bool   `tfsdk:"allow_destructive"`
	IgnoreNotFound   types.Bool   `tfsdk:"ignore_not_found"`
	Response         types.String `tfsdk:"response"`
}

func (r *apiCall) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_call"
}

func (r *apiCall) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	method := func(a schema.StringAttribute) schema.StringAttribute {
		a.Validators = []validator.String{stringvalidator.OneOf(http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete)}
		return a
	}
	again := func(a schema.StringAttribute) schema.StringAttribute {
		a.PlanModifiers = []planmodifier.String{stringplanmodifier.RequiresReplace()}
		return a
	}
	flag := func(description string) schema.BoolAttribute {
		return schema.BoolAttribute{Optional: true, MarkdownDescription: description}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "One OVHcloud API call, made at creation, and optionally another at destruction. For what has no resource yet. " +
			"Nothing is read back, so changes made elsewhere are not seen.",
		Attributes: map[string]schema.Attribute{
			"method":            method(fixed("`GET`, `POST`, `PUT` or `DELETE`.")),
			"path":              fixed("API path, for example `/domain/zone/example.com/refresh`. APIv2 paths start with `/v2/`."),
			"body":              again(optional("JSON body.")),
			"destroy_method":    method(optional("Method of the call made at destruction.")),
			"destroy_path":      optional("Path of the call made at destruction."),
			"destroy_body":      optional("JSON body of the call made at destruction."),
			"allow_destructive": flag("Must be `true` for any `DELETE`."),
			"ignore_not_found":  flag("Treat a 404 as success."),
			"response":          stable("JSON answer of the creation call."),
		},
	}
}

func (r *apiCall) run(ctx context.Context, m apiCallModel, method, path, body string) (string, error) {
	if method == http.MethodDelete && !m.AllowDestructive.ValueBool() {
		return "", fmt.Errorf("DELETE %s needs allow_destructive = true", path)
	}
	if !strings.HasPrefix(path, "/") {
		return "", fmt.Errorf("path must start with /")
	}
	out, err := r.c.raw(ctx, method, path, body)
	if notFound(err) && m.IgnoreNotFound.ValueBool() {
		return "", nil
	}
	return out, err
}

func (r *apiCall) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m apiCallModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.run(ctx, m, m.Method.ValueString(), m.Path.ValueString(), m.Body.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("API call failed", err.Error())
		return
	}
	m.Response = types.StringValue(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *apiCall) Read(context.Context, resource.ReadRequest, *resource.ReadResponse) {}

// Update only records the new destroy call and flags.
func (r *apiCall) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m apiCallModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}

func (r *apiCall) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m apiCallModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.DestroyMethod.IsNull() || m.DestroyPath.IsNull() {
		return
	}
	if _, err := r.run(ctx, m, m.DestroyMethod.ValueString(), m.DestroyPath.ValueString(), m.DestroyBody.ValueString()); err != nil {
		resp.Diagnostics.AddError("API call failed", err.Error())
	}
}

type apiCallData struct{ c *client }

func newAPICallData() datasource.DataSource { return &apiCallData{} }

type apiCallDataModel struct {
	Path     types.String `tfsdk:"path"`
	Response types.String `tfsdk:"response"`
}

func (d *apiCallData) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*client); ok {
		d.c = c
	}
}

func (d *apiCallData) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_call"
}

func (d *apiCallData) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "A `GET` on the OVHcloud API. An APIv2 list returns its first page only.",
		Attributes: map[string]dschema.Attribute{
			"path":     dschema.StringAttribute{Required: true, MarkdownDescription: "API path."},
			"response": dschema.StringAttribute{Computed: true, MarkdownDescription: "JSON answer."},
		},
	}
}

func (d *apiCallData) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m apiCallDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := d.c.raw(ctx, http.MethodGet, m.Path.ValueString(), "")
	if err != nil {
		resp.Diagnostics.AddError("API call failed", err.Error())
		return
	}
	m.Response = types.StringValue(out)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}
