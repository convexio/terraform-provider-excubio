package provider

import (
	"context"
	"sort"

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

type teamMembersResource struct{ c *client.Client }

func newTeamMembersResource() resource.Resource { return &teamMembersResource{} }

type memberModel struct {
	PersonID types.String `tfsdk:"person_id"`
	Role     types.String `tfsdk:"role"`
}

type teamMembersModel struct {
	ID      types.String  `tfsdk:"id"`
	Team    types.String  `tfsdk:"team"`
	Members []memberModel `tfsdk:"members"`
}

func (r *teamMembersResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_team_members"
}

func (r *teamMembersResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The members of a team that are managed by hand, with their roles (setTeamMembers): " +
			"authoritative for them, so a member added by hand elsewhere is removed at the next apply. " +
			"Members who come through the team's IdP group stay; listing one sets their role. " +
			"One resource per team.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The team's slug.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"team": schema.StringAttribute{
				Required:      true,
				Description:   "The team's slug.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{slugValidator()},
			},
			"members": schema.SetNestedAttribute{
				Required:    true,
				Description: "The members and their roles.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"person_id": schema.StringAttribute{
							Required:    true,
							Description: "The person's id (data source excubio_person).",
							Validators:  []validator.String{uuidValidator()},
						},
						"role": schema.StringAttribute{
							Required:    true,
							Description: "member, rotation-manager or team-admin.",
							Validators:  []validator.String{stringvalidator.OneOf("member", "rotation-manager", "team-admin")},
						},
					},
				},
			},
		},
	}
}

func (r *teamMembersResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = configured(req.ProviderData, &resp.Diagnostics)
}

func (m *teamMembersModel) api() []client.MemberRole {
	out := make([]client.MemberRole, 0, len(m.Members))
	for _, x := range m.Members {
		out = append(out, client.MemberRole{PersonID: x.PersonID.ValueString(), Role: x.Role.ValueString()})
	}
	return out
}

// read takes the members added by hand and those of the prior state that
// are still members (an IdP-synced member whose role the state sets).
func (m *teamMembersModel) read(team string, members []client.TeamMember) {
	known := map[string]bool{}
	for _, x := range m.Members {
		known[x.PersonID.ValueString()] = true
	}
	m.ID = types.StringValue(team)
	m.Team = types.StringValue(team)
	m.Members = []memberModel{}
	for _, x := range members {
		if x.Source == "manual" || known[x.PersonID] {
			m.Members = append(m.Members, memberModel{PersonID: types.StringValue(x.PersonID), Role: types.StringValue(x.Role)})
		}
	}
	sort.Slice(m.Members, func(i, j int) bool { return m.Members[i].PersonID.ValueString() < m.Members[j].PersonID.ValueString() })
}

func (r *teamMembersResource) write(ctx context.Context, m *teamMembersModel) error {
	members, err := r.c.SetTeamMembers(ctx, m.Team.ValueString(), m.api())
	if err != nil {
		return err
	}
	m.read(m.Team.ValueString(), members)
	return nil
}

func (r *teamMembersResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m teamMembersModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		apiError(&resp.Diagnostics, "Setting the team's members failed", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *teamMembersResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m teamMembersModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.c.GetTeam(ctx, m.Team.ValueString())
	if client.NotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Reading the team's members failed", err)
		return
	}
	m.read(t.Slug, t.Members)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *teamMembersResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m teamMembersModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.write(ctx, &m); err != nil {
		apiError(&resp.Diagnostics, "Setting the team's members failed", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *teamMembersResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m teamMembersModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.c.SetTeamMembers(ctx, m.Team.ValueString(), nil); err != nil && !client.NotFound(err) {
		apiError(&resp.Diagnostics, "Removing the team's members failed", err)
	}
}

func (r *teamMembersResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}
