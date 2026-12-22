package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

type teamResource struct{ c *client.Client }

func newTeamResource() resource.Resource { return &teamResource{} }

type teamModel struct {
	ID       types.String `tfsdk:"id"`
	Slug     types.String `tfsdk:"slug"`
	Name     types.String `tfsdk:"name"`
	Mail     types.String `tfsdk:"mail"`
	IdpGroup types.String `tfsdk:"idp_group"`
}

func (r *teamResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team"
}

func (r *teamResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A team of the tenant (createTeam). Deleting it deletes its rotations, stakeholders and memberships.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The team's slug.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"slug": schema.StringAttribute{
				Required:      true,
				Description:   "The team's slug: a-z, 0-9 and -, 1 to 64 characters; it can't change, a new slug replaces the team.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{slugValidator(), stringvalidator.NoneOf("excubio")},
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The team's name.",
				Validators:  []validator.String{trimmedValidator()},
			},
			"mail": schema.StringAttribute{
				Optional:    true,
				Description: "The team's e-mail address.",
				Validators:  []validator.String{stringvalidator.RegexMatches(mailRe, "an e-mail address")},
			},
			"idp_group": schema.StringAttribute{
				Optional:    true,
				Description: "The group of the identity provider whose people become members at their login (docs/on-call.md §1 of Excubio).",
			},
		},
	}
}

func (r *teamResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = configured(req.ProviderData, &resp.Diagnostics)
}

func (m *teamModel) api() client.Team {
	return client.Team{Slug: m.Slug.ValueString(), Name: m.Name.ValueString(), Mail: strPtr(m.Mail), IdpGroup: strPtr(m.IdpGroup)}
}

func (m *teamModel) read(t *client.Team) {
	m.ID = types.StringValue(t.Slug)
	m.Slug = types.StringValue(t.Slug)
	m.Name = types.StringValue(t.Name)
	m.Mail = types.StringPointerValue(t.Mail)
	m.IdpGroup = types.StringPointerValue(t.IdpGroup)
}

func (r *teamResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m teamModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.c.CreateTeam(ctx, m.api())
	if err != nil {
		apiError(&resp.Diagnostics, "Creating the team failed", err)
		return
	}
	m.read(t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *teamResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m teamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.c.GetTeam(ctx, m.Slug.ValueString())
	if client.NotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Reading the team failed", err)
		return
	}
	m.read(t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *teamResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m teamModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.c.UpdateTeam(ctx, m.api())
	if err != nil {
		apiError(&resp.Diagnostics, "Changing the team failed", err)
		return
	}
	m.read(t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *teamResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m teamModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.DeleteTeam(ctx, m.Slug.ValueString()); err != nil && !client.NotFound(err) {
		apiError(&resp.Diagnostics, "Deleting the team failed", err)
	}
}

func (r *teamResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
