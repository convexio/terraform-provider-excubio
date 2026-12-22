package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

// excubio_person

type personDataSource struct{ c *client.Client }

func newPersonDataSource() datasource.DataSource { return &personDataSource{} }

type personModel struct {
	Email       types.String `tfsdk:"email"`
	ID          types.String `tfsdk:"id"`
	DisplayName types.String `tfsdk:"display_name"`
}

func (d *personDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_person"
}

func (d *personDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A person of the tenant by e-mail address or login (searchPeople). People come from the identity provider at their first login; the provider doesn't create them.",
		Attributes: map[string]schema.Attribute{
			"email":        schema.StringAttribute{Required: true, Description: "The exact e-mail address or login.", Validators: []validator.String{trimmedValidator()}},
			"id":           schema.StringAttribute{Computed: true, Description: "The person's id."},
			"display_name": schema.StringAttribute{Computed: true, Description: "The person's name."},
		},
	}
}

func (d *personDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.c = configured(req.ProviderData, &resp.Diagnostics)
}

func (d *personDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m personModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := d.c.FindPerson(ctx, m.Email.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "Finding the person failed", err)
		return
	}
	m.ID = types.StringValue(p.ID)
	m.DisplayName = types.StringValue(p.DisplayName)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

// excubio_tenant

type tenantDataSource struct{ c *client.Client }

func newTenantDataSource() datasource.DataSource { return &tenantDataSource{} }

type minimumsModel struct {
	EscalationLevels types.Int64 `tfsdk:"escalation_levels"`
	NumberTest       types.Bool  `tfsdk:"number_test"`
	MinPeople        types.Int64 `tfsdk:"min_people"`
}

type numberModel struct {
	Number  types.String `tfsdk:"number"`
	Media   types.Set    `tfsdk:"media"`
	Country types.String `tfsdk:"country"`
	Part    types.String `tfsdk:"part"`
}

type tenantModel struct {
	RotationMinimums        *minimumsModel `tfsdk:"rotation_minimums"`
	PersonReporting         types.String   `tfsdk:"person_reporting"`
	ContactCallingCodes     types.Set      `tfsdk:"contact_calling_codes"`
	IncidentRetentionMonths types.Int64    `tfsdk:"incident_retention_months"`
	SmsAckCode              types.Bool     `tfsdk:"sms_ack_code"`
	Numbers                 []numberModel  `tfsdk:"numbers"`
}

func (d *tenantDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tenant"
}

func (d *tenantDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The tenant of the provider's endpoint: its settings (getTenantSettings) and its sender, caller and Watch numbers (listSenderNumbers).",
		Attributes: map[string]schema.Attribute{
			"rotation_minimums": schema.SingleNestedAttribute{
				Computed:    true,
				Description: "What every rotation should have; a rotation that misses one is reported, not refused.",
				Attributes: map[string]schema.Attribute{
					"escalation_levels": schema.Int64Attribute{Computed: true, Description: "Escalation levels at least; null: no minimum."},
					"number_test":       schema.BoolAttribute{Computed: true, Description: "Whether a number test is required; null: not."},
					"min_people":        schema.Int64Attribute{Computed: true, Description: "People at least; null: no minimum."},
				},
			},
			"person_reporting":          schema.StringAttribute{Computed: true, Description: "named, aggregated or off."},
			"contact_calling_codes":     schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "Country calling codes allowed for contact numbers, without +."},
			"incident_retention_months": schema.Int64Attribute{Computed: true, Description: "How long incidents are kept."},
			"sms_ack_code":              schema.BoolAttribute{Computed: true, Description: "Whether an SMS reply acknowledges only with the incident's code."},
			"numbers": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The tenant's sender and caller numbers (part cloud) and Watch's (part watch), which people save as contacts.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"number":  schema.StringAttribute{Computed: true, Description: "E.164."},
					"media":   schema.SetAttribute{Computed: true, ElementType: types.StringType, Description: "sms, voice."},
					"country": schema.StringAttribute{Computed: true, Description: "Country calling code without +."},
					"part":    schema.StringAttribute{Computed: true, Description: "cloud or watch."},
				}},
			},
		},
	}
}

func (d *tenantDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.c = configured(req.ProviderData, &resp.Diagnostics)
}

func (d *tenantDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	s, err := d.c.GetTenantSettings(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "Reading the tenant's settings failed", err)
		return
	}
	numbers, err := d.c.ListNumbers(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "Reading the tenant's numbers failed", err)
		return
	}
	m := tenantModel{
		RotationMinimums: &minimumsModel{
			EscalationLevels: types.Int64PointerValue(s.RotationMinimums.EscalationLevels),
			NumberTest:       types.BoolPointerValue(s.RotationMinimums.NumberTest),
			MinPeople:        types.Int64PointerValue(s.RotationMinimums.MinPeople),
		},
		PersonReporting:         types.StringValue(s.PersonReporting),
		ContactCallingCodes:     setOf(s.ContactCallingCodes),
		IncidentRetentionMonths: types.Int64Value(s.IncidentRetentionMonths),
		SmsAckCode:              types.BoolValue(s.SmsAckCode),
		Numbers:                 []numberModel{},
	}
	for _, n := range numbers {
		m.Numbers = append(m.Numbers, numberModel{Number: types.StringValue(n.Number), Media: setOf(n.Media), Country: types.StringValue(n.Country), Part: types.StringValue(n.Part)})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
