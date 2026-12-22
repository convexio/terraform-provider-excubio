package provider

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

// hostLabelRe is a DNS label: the hub's host under its installation's hub
// domain.
var hostLabelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// provisionPoll is how often create reads a vendor-run hub while its
// installation provisions it.
var provisionPoll = 2 * time.Second

type hubResource struct{ c *client.Client }

func newHubResource() resource.Resource { return &hubResource{} }

type hubModel struct {
	ID                      types.String `tfsdk:"id"`
	Name                    types.String `tfsdk:"name"`
	WatchRotation           types.String `tfsdk:"watch_rotation"`
	WatchFallbackNumbers    types.List   `tfsdk:"watch_fallback_numbers"`
	Rotations               types.Set    `tfsdk:"rotations"`
	Hosting                 types.String `tfsdk:"hosting"`
	HostLabel               types.String `tfsdk:"host_label"`
	AdminSubject            types.String `tfsdk:"admin_subject"`
	ProvisioningTimeout     types.String `tfsdk:"provisioning_timeout"`
	EnrolmentTokenTrigger   types.String `tfsdk:"enrolment_token_trigger"`
	EnrolmentToken          types.String `tfsdk:"enrolment_token"`
	EnrolmentTokenExpiresAt types.String `tfsdk:"enrolment_token_expires_at"`
	Version                 types.String `tfsdk:"version"`
	RevokedAt               types.String `tfsdk:"revoked_at"`
	URL                     types.String `tfsdk:"url"`
	State                   types.String `tfsdk:"state"`
	ProvisioningError       types.String `tfsdk:"provisioning_error"`
}

func (r *hubResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hub"
}

func (r *hubResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replace := []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A hub of the tenant (createHub): its registration in the cloud with the rotation allowlist and what Watch pages for it, " +
			"and, for a hub the customer runs, its one-time enrolment token; a hub the vendor runs is provisioned on an installation of the vendor. " +
			"Destroying it decommissions the hub (revokeHub with decommission): the cloud keeps it, with its name. The hub's own spec is not the provider's.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The hub's id.", PlanModifiers: keep},
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "The hub's name, unique in the tenant, decommissioned hubs included; it can't change, a new name replaces the hub.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{trimmedValidator(), stringvalidator.LengthAtMost(100)},
			},
			"watch_rotation": schema.StringAttribute{
				Required:    true,
				Description: "team/rotation that Watch pages when the hub is silent.",
				Validators:  []validator.String{stringvalidator.RegexMatches(teamRotationRe, "team/rotation")},
			},
			"watch_fallback_numbers": schema.ListAttribute{
				ElementType: types.StringType,
				Required:    true,
				Sensitive:   true,
				Description: "1 to 10 E.164 numbers Watch texts when the Watch rotation can't be paged. The cloud doesn't read them back, so a change made elsewhere is not seen.",
				Validators: []validator.List{
					listvalidator.SizeBetween(1, 10),
					listvalidator.ValueStringsAre(stringvalidator.RegexMatches(e164Re, "an E.164 number such as +15550100123")),
				},
			},
			"rotations": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				Description: "The allowlist: globs over team/rotation the hub may page and receives; empty by default.",
				Validators: []validator.Set{
					setvalidator.SizeAtMost(500),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(globRe, "a glob over team/rotation, such as ops/* "), stringvalidator.LengthAtMost(200)),
				},
			},
			"hosting": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Default:       stringdefault.StaticString("self"),
				Description:   "self (default): the customer runs the hub and enrols it with the enrolment token; vendor: the cloud places it on an installation of the vendor, which provisions and enrols it. A change replaces the hub.",
				Validators:    []validator.String{stringvalidator.OneOf("self", "vendor")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"host_label": schema.StringAttribute{
				Optional:      true,
				Computed:      true,
				Description:   "hosting vendor: the hub's host label, its URL https://<host_label>.<hub domain>, unique within its installation; unset, the cloud's default (the tenant's slug and the hub's name). A change replaces the hub.",
				Validators:    []validator.String{stringvalidator.RegexMatches(hostLabelRe, "a DNS label of lower-case letters, digits and dashes, at most 63")},
				PlanModifiers: replace,
			},
			"admin_subject": schema.StringAttribute{
				Optional:    true,
				Description: "hosting vendor: the IdP subject at the installation's identity provider of the hub's first admin, required with a service-account token; taken at the creation only. The cloud doesn't read it back.",
				Validators:  []validator.String{stringvalidator.LengthBetween(1, 254), trimmedValidator()},
			},
			"provisioning_timeout": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Default:     stringdefault.StaticString("30m"),
				Description: "hosting vendor: how long the creation waits for the installation to provision the hub, such as 30m (the default).",
				Validators:  []validator.String{durationValidator()},
			},
			"enrolment_token_trigger": schema.StringAttribute{
				Optional:    true,
				Description: "hosting self: any value; a change issues a new enrolment token (issueEnrolmentToken), valid 24 h, which renews the hub's certificate and ends a revocation when the hub enrols with it.",
			},
			"enrolment_token": schema.StringAttribute{
				Computed:      true,
				Sensitive:     true,
				Description:   "hosting self: the enrolment token (exe_…) of the creation or of the last enrolment_token_trigger change. The cloud shows it once, so it is null after an import; null for a hub the vendor runs.",
				PlanModifiers: keep,
			},
			"enrolment_token_expires_at": schema.StringAttribute{Computed: true, Description: "When enrolment_token ends.", PlanModifiers: keep},
			"version":                    schema.StringAttribute{Computed: true, Description: "The version the hub last reported; null until it enrolled."},
			"revoked_at":                 schema.StringAttribute{Computed: true, Description: "When the hub's certificate was revoked; null while it is valid."},
			"url":                        schema.StringAttribute{Computed: true, Description: "The URL of a hub the vendor runs: its host label under its installation's hub domain; null for a hub the customer runs."},
			"state":                      schema.StringAttribute{Computed: true, Description: "not_enrolled, provisioning, enrolled, failed, revoked or decommissioned (the API's HubState)."},
			"provisioning_error":         schema.StringAttribute{Computed: true, Description: "Why the installation failed to provision the hub (state failed); null otherwise."},
		},
	}
}

func (r *hubResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = configured(req.ProviderData, &resp.Diagnostics)
}

// ValidateConfig: host_label and admin_subject are a vendor-run hub's,
// enrolment_token_trigger one the customer runs.
func (r *hubResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m hubModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.Hosting.IsUnknown() {
		return
	}
	vendor := m.Hosting.ValueString() == "vendor"
	if vendor && !m.EnrolmentTokenTrigger.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("enrolment_token_trigger"), "No enrolment token for a hub the vendor runs",
			"Its installation enrols a hub the vendor runs; enrolment_token_trigger is for hosting self.")
	}
	if !vendor {
		for name, v := range map[string]types.String{"host_label": m.HostLabel, "admin_subject": m.AdminSubject} {
			if !v.IsNull() {
				resp.Diagnostics.AddAttributeError(path.Root(name), name+" is for hosting vendor", "A hub the customer runs (hosting self) has no "+name+".")
			}
		}
	}
}

// ModifyPlan: a new trigger means a new token.
func (r *hubResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var plan, state hubModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.EnrolmentTokenTrigger.Equal(state.EnrolmentTokenTrigger) {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("enrolment_token"), types.StringUnknown())...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("enrolment_token_expires_at"), types.StringUnknown())...)
	}
}

func (m *hubModel) change(ctx context.Context, diags *diag.Diagnostics) client.HubChange {
	var numbers []string
	diags.Append(m.WatchFallbackNumbers.ElementsAs(ctx, &numbers, false)...)
	return client.HubChange{
		Name:                 m.Name.ValueString(),
		WatchRotation:        m.WatchRotation.ValueString(),
		WatchFallbackNumbers: numbers,
		Rotations:            setStrings(ctx, m.Rotations, diags),
	}
}

// hostLabel is the host label of a vendor-run hub's URL
// (https://<host label>.<hub domain>).
func hostLabel(u *string) types.String {
	if u == nil {
		return types.StringNull()
	}
	p, err := url.Parse(*u)
	if err != nil || p.Hostname() == "" {
		return types.StringNull()
	}
	label, _, _ := strings.Cut(p.Hostname(), ".")
	return types.StringValue(label)
}

func (m *hubModel) read(e *client.Hub) {
	m.ID = types.StringValue(e.ID)
	m.Name = types.StringValue(e.Name)
	m.WatchRotation = types.StringValue(e.WatchRotation)
	m.Rotations = setOf(e.Rotations)
	m.Version = types.StringPointerValue(e.Version)
	m.RevokedAt = types.StringPointerValue(e.RevokedAt)
	m.URL = types.StringPointerValue(e.URL)
	m.State = types.StringValue(e.State)
	m.ProvisioningError = types.StringPointerValue(e.ProvisioningError)
	if e.Hosting == "self" {
		m.Hosting = types.StringValue("self")
		m.HostLabel = types.StringNull()
	} else {
		m.Hosting = types.StringValue("vendor")
		m.HostLabel = hostLabel(e.URL)
	}
	if m.ProvisioningTimeout.IsNull() || m.ProvisioningTimeout.IsUnknown() {
		m.ProvisioningTimeout = types.StringValue("30m")
	}
	if m.EnrolmentToken.IsUnknown() {
		m.EnrolmentToken = types.StringNull()
	}
	if m.EnrolmentTokenExpiresAt.IsUnknown() {
		m.EnrolmentTokenExpiresAt = types.StringNull()
	}
}

func (r *hubResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m hubModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := client.HubCreate{HubChange: m.change(ctx, &resp.Diagnostics), Hosting: m.Hosting.ValueString()}
	if resp.Diagnostics.HasError() {
		return
	}
	vendor := body.Hosting == "vendor"
	if vendor {
		body.HostLabel = m.HostLabel.ValueString()
		body.AdminSubject = m.AdminSubject.ValueString()
	}
	e, token, err := r.c.CreateHub(ctx, body)
	if err != nil {
		apiError(&resp.Diagnostics, "Creating the hub failed", err)
		return
	}
	m.EnrolmentToken = types.StringNull()
	m.EnrolmentTokenExpiresAt = types.StringNull()
	if token.Token != "" {
		m.EnrolmentToken = types.StringValue(token.Token)
		m.EnrolmentTokenExpiresAt = types.StringValue(token.ExpiresAt)
	}
	if vendor {
		e, err = r.waitProvisioned(ctx, e, m.ProvisioningTimeout.ValueString())
	}
	m.read(e)
	// The hub exists: the state keeps it even when its provisioning failed
	// or took too long, so the next apply replaces it.
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
	if err != nil {
		resp.Diagnostics.AddError("The hub was not provisioned", err.Error())
	} else if e.State == "failed" {
		resp.Diagnostics.AddError("The hub's provisioning failed", "The installation reports: "+m.ProvisioningError.ValueString())
	}
}

// waitProvisioned reads a vendor-run hub until its installation has
// provisioned it (any state but provisioning), or until timeout.
func (r *hubResource) waitProvisioned(ctx context.Context, e *client.Hub, timeout string) (*client.Hub, error) {
	seconds, _ := durationSeconds(timeout)
	deadline := time.Now().Add(time.Duration(seconds) * time.Second)
	for e.State == "provisioning" {
		if !time.Now().Before(deadline) {
			return e, fmt.Errorf("the installation didn't provision the hub within provisioning_timeout (%s); it is still provisioning", timeout)
		}
		select {
		case <-ctx.Done():
			return e, ctx.Err()
		case <-time.After(provisionPoll):
		}
		next, err := r.c.GetHub(ctx, e.ID)
		if err != nil {
			return e, err
		}
		e = next
	}
	return e, nil
}

func (r *hubResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m hubModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := r.c.GetHub(ctx, m.ID.ValueString())
	if client.NotFound(err) || err == nil && e.DecommissionedAt != nil {
		// A decommissioned hub is gone for the configuration.
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Reading the hub failed", err)
		return
	}
	m.read(e)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *hubResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, state hubModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := m.change(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	e, err := r.c.UpdateHub(ctx, m.ID.ValueString(), body)
	if err != nil {
		apiError(&resp.Diagnostics, "Changing the hub failed", err)
		return
	}
	if !m.EnrolmentTokenTrigger.Equal(state.EnrolmentTokenTrigger) {
		token, err := r.c.IssueEnrolmentToken(ctx, m.ID.ValueString())
		if err != nil {
			apiError(&resp.Diagnostics, "Issuing an enrolment token failed", err)
			return
		}
		m.EnrolmentToken = types.StringValue(token.Token)
		m.EnrolmentTokenExpiresAt = types.StringValue(token.ExpiresAt)
	}
	m.read(e)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *hubResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m hubModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.RevokeHub(ctx, m.ID.ValueString(), true); err != nil && !client.NotFound(err) {
		apiError(&resp.Diagnostics, "Decommissioning the hub failed", err)
	}
}

// ImportState takes the hub's id or its name. The fallback numbers, which
// the cloud doesn't read back, come from the configuration at the next
// apply, as does a vendor-run hub's admin_subject, which the creation
// alone takes.
func (r *hubResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := req.ID
	if !uuidRe.MatchString(id) {
		e, err := r.c.FindHub(ctx, id)
		if err != nil {
			apiError(&resp.Diagnostics, "Finding the hub failed", err)
			return
		}
		if e == nil {
			resp.Diagnostics.AddError("No such hub", "The tenant has no hub named "+id+".")
			return
		}
		id = e.ID
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("watch_fallback_numbers"), types.ListNull(types.StringType))...)
}
