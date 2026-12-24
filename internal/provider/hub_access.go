package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/resourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

// The Hub has no update operation for service accounts or bindings.
type hubAccess struct {
	c      *client.Client
	remove func(*client.Client, context.Context, string) error
}

func (r *hubAccess) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = configuredHub(req.ProviderData, &resp.Diagnostics)
}

func configuredHub(data any, diags *diag.Diagnostics) *client.Client {
	if data == nil {
		return nil
	}
	clients, ok := data.(apiClients)
	if !ok || clients.hub == nil {
		diags.AddError("Missing Hub configuration", "Set hub_endpoint and hub_token for Hub resources.")
	}
	return clients.hub
}

func (r *hubAccess) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !uuidRe.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid Hub ID", "Import by UUID in lower case.")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func (r *hubAccess) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Unexpected update", "Changing this Hub resource requires replacement.")
}

func (r *hubAccess) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var id types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.remove(r.c, ctx, id.ValueString()); err != nil && !client.NotFound(err) {
		apiError(&resp.Diagnostics, "Deleting Hub resource failed", err)
	}
}

func immutableString(required bool, description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		Required: required, Optional: !required, Description: description,
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
		Validators:    validators,
	}
}

type serviceAccountResource struct{ hubAccess }

func newServiceAccountResource() resource.Resource {
	return &serviceAccountResource{hubAccess{remove: (*client.Client).DeleteServiceAccount}}
}

type serviceAccountModel struct {
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

func (r *serviceAccountResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hub_service_account"
}

func (r *serviceAccountResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A Hub service account. Replacement or deletion removes its bindings and tokens.",
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Computed: true, Description: "Service account UUID."},
			"display_name": immutableString(true, "Display name. Renaming replaces the account.", trimmedValidator()),
			"created_at":   schema.StringAttribute{Computed: true, Description: "Creation time in RFC 3339 format."},
		},
	}
}

func (m *serviceAccountModel) read(a *client.ServiceAccount) {
	m.ID = types.StringValue(a.ID)
	m.DisplayName = types.StringValue(a.DisplayName)
	m.CreatedAt = types.StringValue(a.CreatedAt)
}

func (r *serviceAccountResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m serviceAccountModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.c.CreateServiceAccount(ctx, m.DisplayName.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "Creating Hub service account failed", err)
		return
	}
	m.read(a)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *serviceAccountResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m serviceAccountModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.c.GetServiceAccount(ctx, m.ID.ValueString())
	if client.NotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Reading Hub service account failed", err)
		return
	}
	m.read(a)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

type roleBindingResource struct{ hubAccess }

func newRoleBindingResource() resource.Resource {
	return &roleBindingResource{hubAccess{remove: (*client.Client).DeleteRoleBinding}}
}

type roleBindingModel struct {
	ID        types.String `tfsdk:"id"`
	UserID    types.String `tfsdk:"user_id"`
	IDPGroup  types.String `tfsdk:"idp_group"`
	Role      types.String `tfsdk:"role"`
	ScopeTeam types.String `tfsdk:"scope_team"`
	State     types.String `tfsdk:"state"`
}

func (r *roleBindingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hub_role_binding"
}

func (r *roleBindingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Bind one Hub user or IdP group to a role. Changes replace the binding. Destroy removes it subject to Hub admin protections.",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, Description: "Binding UUID."},
			"user_id":    immutableString(false, "User or service account UUID. Set exactly one of user_id and idp_group.", uuidValidator()),
			"idp_group":  immutableString(false, "Group from the identity provider.", trimmedValidator()),
			"role":       immutableString(true, "One of viewer, responder, author, approver, operator, admin or secret-admin.", stringvalidator.OneOf("viewer", "responder", "author", "approver", "operator", "admin", "secret-admin")),
			"scope_team": immutableString(false, "Team name. Omit for Hub-wide roles, including admin and secret-admin.", trimmedValidator()),
			"state":      schema.StringAttribute{Computed: true, Description: "Either active or pending. A second administrator confirms pending bindings in the Hub."},
		},
	}
}

func (r *roleBindingResource) ConfigValidators(context.Context) []resource.ConfigValidator {
	return []resource.ConfigValidator{resourcevalidator.ExactlyOneOf(path.MatchRoot("user_id"), path.MatchRoot("idp_group"))}
}

func (r *roleBindingResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m roleBindingModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if !m.ScopeTeam.IsNull() && !m.ScopeTeam.IsUnknown() && (m.Role.ValueString() == "admin" || m.Role.ValueString() == "secret-admin") {
		resp.Diagnostics.AddAttributeError(path.Root("scope_team"), "Invalid team scope", "Hub admin and secret-admin bindings must be Hub-wide.")
	}
}

func (m *roleBindingModel) read(b *client.RoleBinding) {
	m.ID = types.StringValue(b.ID)
	m.UserID = types.StringPointerValue(b.UserID)
	m.IDPGroup = types.StringPointerValue(b.IDPGroup)
	m.Role = types.StringValue(b.Role)
	m.ScopeTeam = types.StringPointerValue(b.ScopeTeam)
	m.State = types.StringValue(b.State)
}

func (r *roleBindingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m roleBindingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.c.CreateRoleBinding(ctx, client.RoleBinding{UserID: strPtr(m.UserID), IDPGroup: strPtr(m.IDPGroup), Role: m.Role.ValueString(), ScopeTeam: strPtr(m.ScopeTeam)})
	if err != nil {
		apiError(&resp.Diagnostics, "Creating Hub role binding failed", err)
		return
	}
	m.read(b)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *roleBindingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m roleBindingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.c.GetRoleBinding(ctx, m.ID.ValueString())
	if client.NotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Reading Hub role binding failed", err)
		return
	}
	m.read(b)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
