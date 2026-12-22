package provider

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

type rotationResource struct{ c *client.Client }

func newRotationResource() resource.Resource { return &rotationResource{} }

type windowModel struct {
	Days types.Set    `tfsdk:"days"`
	From types.String `tfsdk:"from"`
	To   types.String `tfsdk:"to"`
}

type layerModel struct {
	Name         types.String  `tfsdk:"name"`
	Pattern      types.String  `tfsdk:"pattern"`
	Length       types.String  `tfsdk:"length"`
	Handover     types.String  `tfsdk:"handover"`
	HandoverDay  types.Int64   `tfsdk:"handover_day"`
	Mode         types.String  `tfsdk:"mode"`
	MinOnDuty    types.Int64   `tfsdk:"min_on_duty"`
	MaxDuty      types.String  `tfsdk:"max_duty"`
	People       types.List    `tfsdk:"people"`
	StartsAt     types.String  `tfsdk:"starts_at"`
	EndsAt       types.String  `tfsdk:"ends_at"`
	Anchor       types.String  `tfsdk:"anchor"`
	Restrictions []windowModel `tfsdk:"restrictions"`
	CalendarID   types.String  `tfsdk:"calendar_id"`
	Holidays     types.String  `tfsdk:"holidays"`
}

type levelModel struct {
	Target types.String `tfsdk:"target"`
	After  types.String `tfsdk:"after"`
}

type escalationModel struct {
	Levels     []levelModel `tfsdk:"levels"`
	Repeat     types.Int64  `tfsdk:"repeat"`
	AckTimeout types.String `tfsdk:"ack_timeout"`
}

type groupingModel struct {
	Window         types.String `tfsdk:"window"`
	StormIncidents types.Int64  `tfsdk:"storm_incidents"`
	StormWindow    types.String `tfsdk:"storm_window"`
}

type numberTestModel struct {
	Days types.Set    `tfsdk:"days"`
	Time types.String `tfsdk:"time"`
}

type handsetStepModel struct {
	Medium types.String `tfsdk:"medium"`
	Wait   types.String `tfsdk:"wait"`
}

type handsetModel struct {
	Number       types.String       `tfsdk:"number"`
	NumberMasked types.String       `tfsdk:"number_masked"`
	MediaChain   []handsetStepModel `tfsdk:"media_chain"`
}

type rotationModel struct {
	ID             types.String     `tfsdk:"id"`
	Team           types.String     `tfsdk:"team"`
	Slug           types.String     `tfsdk:"slug"`
	Name           types.String     `tfsdk:"name"`
	Timezone       types.String     `tfsdk:"timezone"`
	Version        types.String     `tfsdk:"version"`
	Layers         []layerModel     `tfsdk:"layers"`
	Escalation     *escalationModel `tfsdk:"escalation"`
	Grouping       *groupingModel   `tfsdk:"grouping"`
	MinMedia       types.Set        `tfsdk:"min_media"`
	GapFallback    types.Set        `tfsdk:"gap_fallback"`
	ResolveMessage types.Bool       `tfsdk:"resolve_message"`
	NumberTest     *numberTestModel `tfsdk:"number_test"`
	Handset        *handsetModel    `tfsdk:"handset"`
}

// The cloud's defaults of a rotation's escalation and grouping.
const (
	defaultWindow         = "10m"
	defaultStormIncidents = 3
	defaultStormWindow    = "5m"
)

var (
	levelType      = types.ObjectType{AttrTypes: map[string]attr.Type{"target": types.StringType, "after": types.StringType}}
	escalationType = map[string]attr.Type{"levels": types.ListType{ElemType: levelType}, "repeat": types.Int64Type, "ack_timeout": types.StringType}
	groupingType   = map[string]attr.Type{"window": types.StringType, "storm_incidents": types.Int64Type, "storm_window": types.StringType}
	windowType     = types.ObjectType{AttrTypes: map[string]attr.Type{"days": types.SetType{ElemType: types.StringType}, "from": types.StringType, "to": types.StringType}}
)

func (r *rotationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_rotation"
}

func (r *rotationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	days := setvalidator.ValueStringsAre(stringvalidator.OneOf(weekdays...))
	resp.Schema = schema.Schema{
		Description: "A rotation of a team with its layers, escalation and grouping (createRotation, replaceRotation). " +
			"The people of its layers and gap_fallback must be members of the team.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "team/slug.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"team": schema.StringAttribute{
				Required:      true,
				Description:   "The team's slug.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{slugValidator()},
			},
			"slug": schema.StringAttribute{
				Required:      true,
				Description:   "The rotation's slug, unique in the team; a new slug replaces the rotation.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{slugValidator()},
			},
			"name":     schema.StringAttribute{Required: true, Description: "The rotation's name.", Validators: []validator.String{trimmedValidator()}},
			"timezone": schema.StringAttribute{Required: true, Description: "The IANA time zone of all the rotation's times, such as Europe/Berlin.", Validators: []validator.String{trimmedValidator()}},
			"version": schema.StringAttribute{
				Computed:    true,
				Description: "The rotation's version; a change is applied only while the rotation is at the version last read (If-Match).",
			},
			"layers": schema.ListNestedAttribute{
				Required:    true,
				Description: "The layers, evaluated top-down; the first that covers a time decides.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name":    schema.StringAttribute{Required: true, Description: "The layer's name."},
					"pattern": schema.StringAttribute{Required: true, Description: "daily, weekly or custom.", Validators: []validator.String{stringvalidator.OneOf("daily", "weekly", "custom")}},
					"length": schema.StringAttribute{
						Optional:    true,
						Description: "custom only: whole days (2d) or whole hours (12h).",
						Validators:  []validator.String{stringvalidator.RegexMatches(lengthRe, "whole days (2d, 1 to 366) or whole hours (12h, 1 to 8784)")},
					},
					"handover": schema.StringAttribute{
						Optional:    true,
						Description: "The local hand-over time HH:MM; required except for hour patterns, whose anchor sets the hand-overs.",
						Validators:  []validator.String{hhmmValidator()},
					},
					"handover_day": schema.Int64Attribute{
						Optional:    true,
						Description: "weekly only: the hand-over's weekday, 1 (Monday) to 7; default the anchor's weekday.",
						Validators:  []validator.Int64{int64validator.Between(1, 7)},
					},
					"mode": schema.StringAttribute{
						Optional: true, Computed: true, Default: stringdefault.StaticString("one"),
						Description: "one (the current person), all (everyone of the layer) or punch (everyone punched in).",
						Validators:  []validator.String{stringvalidator.OneOf("one", "all", "punch")},
					},
					"min_on_duty": schema.Int64Attribute{Optional: true, Description: "punch layers: people punched in at least.", Validators: []validator.Int64{int64validator.AtLeast(0)}},
					"max_duty": schema.StringAttribute{
						Optional: true, Description: "punch layers: the longest punch-in, 1m to 7d.",
						Validators: []validator.String{durationWithin{60, 7 * 86400}},
					},
					"people": schema.ListAttribute{
						ElementType: types.StringType,
						Required:    true,
						Description: "The people's ids in order. The cloud continues the order from the person on call when the people change; the provider treats an order that starts elsewhere as the same.",
						Validators:  []validator.List{listvalidator.ValueStringsAre(uuidValidator()), listvalidator.UniqueValues()},
					},
					"starts_at": schema.StringAttribute{Required: true, Description: "The start of coverage, RFC 3339.", Validators: []validator.String{rfc3339Validator{}}},
					"ends_at":   schema.StringAttribute{Optional: true, Description: "The end of coverage, RFC 3339, after starts_at.", Validators: []validator.String{rfc3339Validator{}}},
					"anchor": schema.StringAttribute{
						Optional: true, Computed: true,
						Description: "The start of the pattern, RFC 3339; default starts_at. A change of the people moves it to the start of the current shift unless it is set to another time.",
						Validators:  []validator.String{rfc3339Validator{}},
					},
					"restrictions": schema.ListNestedAttribute{
						Optional: true, Computed: true,
						Default:     listdefault.StaticValue(types.ListValueMust(windowType, []attr.Value{})),
						Description: "Windows the layer covers: weekdays a window starts on, and from and to as local HH:MM (to before from: the next day; equal: 24 hours).",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"days": schema.SetAttribute{ElementType: types.StringType, Required: true, Description: "mon … sun.", Validators: []validator.Set{days}},
							"from": schema.StringAttribute{Required: true, Description: "HH:MM.", Validators: []validator.String{hhmmValidator()}},
							"to":   schema.StringAttribute{Required: true, Description: "HH:MM.", Validators: []validator.String{hhmmValidator()}},
						}},
					},
					"calendar_id": schema.StringAttribute{Optional: true, Description: "A holiday calendar of the tenant (listCalendars).", Validators: []validator.String{uuidValidator()}},
					"holidays": schema.StringAttribute{
						Optional: true, Computed: true, Default: stringdefault.StaticString("uncovered"),
						Description: "uncovered (holidays not covered), only (only holidays) or ignore.",
						Validators:  []validator.String{stringvalidator.OneOf("uncovered", "only", "ignore")},
					},
				}},
			},
			"escalation": schema.SingleNestedAttribute{
				Optional: true, Computed: true,
				Default: objectdefault.StaticValue(types.ObjectValueMust(escalationType, map[string]attr.Value{
					"levels": types.ListValueMust(levelType, []attr.Value{}), "repeat": types.Int64Value(0), "ack_timeout": types.StringNull(),
				})),
				Description: "Escalation; without levels: one level, on-call for 30 min.",
				Attributes: map[string]schema.Attribute{
					"levels": schema.ListNestedAttribute{
						Optional: true, Computed: true,
						Default:     listdefault.StaticValue(types.ListValueMust(levelType, []attr.Value{})),
						Description: "The levels in order.",
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"target": schema.StringAttribute{
								Required:    true,
								Description: "on-call, next-in-layer, rotation:<slug>, rotation:<team>/<slug> or person:<id>.",
								Validators:  []validator.String{stringvalidator.RegexMatches(targetRe, "on-call, next-in-layer, rotation:<slug>, rotation:<team>/<slug> or person:<id>")},
							},
							"after": schema.StringAttribute{Required: true, Description: "How long the level lasts without a response, 1m to 24h.", Validators: []validator.String{durationWithin{60, 86400}}},
						}},
					},
					"repeat": schema.Int64Attribute{
						Optional: true, Computed: true, Default: int64default.StaticInt64(0),
						Description: "Repeats of the levels, 0 to 5.", Validators: []validator.Int64{int64validator.Between(0, 5)},
					},
					"ack_timeout": schema.StringAttribute{
						Optional: true, Description: "How long an acknowledgement holds, 15m to 7d.",
						Validators: []validator.String{durationWithin{900, 7 * 86400}},
					},
				},
			},
			"grouping": schema.SingleNestedAttribute{
				Optional: true, Computed: true,
				Default: objectdefault.StaticValue(types.ObjectValueMust(groupingType, map[string]attr.Value{
					"window": types.StringValue(defaultWindow), "storm_incidents": types.Int64Value(defaultStormIncidents), "storm_window": types.StringValue(defaultStormWindow),
				})),
				Description: "Grouping of alerts into incidents and the storm guard.",
				Attributes: map[string]schema.Attribute{
					"window": schema.StringAttribute{
						Optional: true, Computed: true, Default: stringdefault.StaticString(defaultWindow),
						Description: "The grouping window.", Validators: []validator.String{durationValidator()},
					},
					"storm_incidents": schema.Int64Attribute{
						Optional: true, Computed: true, Default: int64default.StaticInt64(defaultStormIncidents),
						Description: "Incidents within storm_window that start a storm.",
					},
					"storm_window": schema.StringAttribute{
						Optional: true, Computed: true, Default: stringdefault.StaticString(defaultStormWindow),
						Description: "The storm guard's window.", Validators: []validator.String{durationValidator()},
					},
				},
			},
			"min_media": schema.SetAttribute{
				ElementType: types.StringType, Optional: true, Computed: true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				Description: "Media every person on call must have: push, sms, voice.",
				Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.OneOf("push", "sms", "voice"))},
			},
			"gap_fallback": schema.SetAttribute{
				ElementType: types.StringType, Optional: true, Computed: true,
				Default:     setdefault.StaticValue(types.SetValueMust(types.StringType, []attr.Value{})),
				Description: "People paged in a gap; members of the team.",
				Validators:  []validator.Set{setvalidator.ValueStringsAre(uuidValidator())},
			},
			"resolve_message": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether the people paged get a message when the incident resolves.",
			},
			"number_test": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "A weekly test message to the people on call.",
				Attributes: map[string]schema.Attribute{
					"days": schema.SetAttribute{ElementType: types.StringType, Required: true, Description: "mon … sun.", Validators: []validator.Set{days}},
					"time": schema.StringAttribute{Required: true, Description: "Local time HH:MM.", Validators: []validator.String{hhmmValidator()}},
				},
			},
			"handset": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "A phone passed on at hand-over: deliveries for the person on call go to it.",
				Attributes: map[string]schema.Attribute{
					"number": schema.StringAttribute{
						Required: true, Sensitive: true,
						Description: "E.164. The cloud doesn't read it back, so a change made elsewhere is not seen.",
						Validators:  []validator.String{stringvalidator.RegexMatches(e164Re, "an E.164 number such as +15550100123")},
					},
					"number_masked": schema.StringAttribute{Computed: true, Description: "The number as the cloud shows it."},
					"media_chain": schema.ListNestedAttribute{
						Required:    true,
						Description: "The steps, at least one.",
						Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
						NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
							"medium": schema.StringAttribute{Required: true, Description: "sms or voice.", Validators: []validator.String{stringvalidator.OneOf("sms", "voice")}},
							"wait": schema.StringAttribute{
								Optional: true, Computed: true, Default: stringdefault.StaticString("0m"),
								Description: "The wait before the step, 0 to 30m.", Validators: []validator.String{durationWithin{0, 1800}},
							},
						}},
					},
				},
			},
		},
	}
}

func (r *rotationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = configured(req.ProviderData, &resp.Diagnostics)
}

// ValidateConfig checks what spans attributes, as the cloud does.
func (r *rotationResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var layers []layerModel
	if d := req.Config.GetAttribute(ctx, path.Root("layers"), &layers); d.HasError() {
		return // unknown yet
	}
	for i, l := range layers {
		at := path.Root("layers").AtListIndex(i)
		if l.Pattern.IsUnknown() || l.Length.IsUnknown() || l.Handover.IsUnknown() {
			continue
		}
		custom := l.Pattern.ValueString() == "custom"
		if custom != !l.Length.IsNull() {
			resp.Diagnostics.AddAttributeError(at.AtName("length"), "Invalid layer", "A custom pattern has a length, and only a custom pattern.")
		}
		hours := !l.Length.IsNull() && strings.HasSuffix(l.Length.ValueString(), "h")
		if hours != l.Handover.IsNull() {
			resp.Diagnostics.AddAttributeError(at.AtName("handover"), "Invalid layer", "handover is HH:MM, except for hour patterns, which have none.")
		}
		if !l.HandoverDay.IsNull() && !l.HandoverDay.IsUnknown() && l.Pattern.ValueString() != "weekly" {
			resp.Diagnostics.AddAttributeError(at.AtName("handover_day"), "Invalid layer", "Only a weekly pattern has a handover_day.")
		}
	}
}

// ModifyPlan predicts the anchors: a kept layer keeps its anchor unless
// its people change, a new one starts at starts_at.
func (r *rotationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var planLayers, configLayers []layerModel
	if d := req.Plan.GetAttribute(ctx, path.Root("layers"), &planLayers); d.HasError() {
		return
	}
	if d := req.Config.GetAttribute(ctx, path.Root("layers"), &configLayers); d.HasError() {
		return
	}
	var stateLayers []layerModel
	if !req.State.Raw.IsNull() {
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("layers"), &stateLayers)...)
	}
	changed := false
	for i := range planLayers {
		p := &planLayers[i]
		kept := i < len(stateLayers)
		if i < len(configLayers) && !configLayers[i].Anchor.IsNull() {
			if kept && peopleChanged(ctx, stateLayers[i], *p) && sameInstant(configLayers[i].Anchor, stateLayers[i].Anchor) {
				p.Anchor = types.StringUnknown()
				changed = true
				resp.Diagnostics.AddAttributeWarning(path.Root("layers").AtListIndex(i).AtName("anchor"), "The cloud re-anchors this layer",
					"The layer's people change while anchor is the stored one, so the cloud moves the anchor to the start of the current shift. Leave anchor unset to follow it.")
			}
			continue
		}
		switch {
		case kept && !peopleChanged(ctx, stateLayers[i], *p):
			p.Anchor = stateLayers[i].Anchor
		case kept:
			p.Anchor = types.StringUnknown()
		default:
			p.Anchor = p.StartsAt
		}
		changed = true
	}
	if changed {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("layers"), planLayers)...)
	}
}

func sameInstant(a, b types.String) bool {
	if a.IsNull() || a.IsUnknown() || b.IsNull() || b.IsUnknown() {
		return false
	}
	x, err1 := time.Parse(time.RFC3339Nano, a.ValueString())
	y, err2 := time.Parse(time.RFC3339Nano, b.ValueString())
	return err1 == nil && err2 == nil && x.Equal(y)
}

// peopleChanged: the layer's people are not the same order (from any start).
func peopleChanged(ctx context.Context, old, planned layerModel) bool {
	if planned.People.IsUnknown() || old.People.IsUnknown() {
		return true
	}
	var a, b []string
	if old.People.ElementsAs(ctx, &a, false).HasError() || planned.People.ElementsAs(ctx, &b, false).HasError() {
		return true
	}
	return !cyclic(a, b)
}

func (m *rotationModel) api(ctx context.Context, diags *diag.Diagnostics) client.Rotation {
	r := client.Rotation{
		Slug:     m.Slug.ValueString(),
		Name:     m.Name.ValueString(),
		Timezone: m.Timezone.ValueString(),
		Layers:   []client.Layer{},
		Grouping: &client.Grouping{Window: defaultWindow, StormIncidents: defaultStormIncidents, StormWindow: defaultStormWindow},
		Escalation: &client.Escalation{
			Levels: []client.Level{},
		},
		MinMedia:       setStrings(ctx, m.MinMedia, diags),
		GapFallback:    setStrings(ctx, m.GapFallback, diags),
		ResolveMessage: m.ResolveMessage.ValueBoolPointer(),
	}
	for _, l := range m.Layers {
		people := []string{}
		diags.Append(l.People.ElementsAs(ctx, &people, false)...)
		layer := client.Layer{
			Name: l.Name.ValueString(), Pattern: l.Pattern.ValueString(), Length: strPtr(l.Length), Handover: strPtr(l.Handover),
			HandoverDay: intPtr(l.HandoverDay), Mode: strPtr(l.Mode), MinOnDuty: intPtr(l.MinOnDuty), MaxDuty: strPtr(l.MaxDuty),
			People: people, StartsAt: l.StartsAt.ValueString(), EndsAt: strPtr(l.EndsAt), Anchor: strPtr(l.Anchor),
			Restrictions: []client.Window{}, CalendarID: strPtr(l.CalendarID), Holidays: strPtr(l.Holidays),
		}
		for _, w := range l.Restrictions {
			layer.Restrictions = append(layer.Restrictions, client.Window{Days: weekOrder(setStrings(ctx, w.Days, diags)), From: w.From.ValueString(), To: w.To.ValueString()})
		}
		r.Layers = append(r.Layers, layer)
	}
	if e := m.Escalation; e != nil {
		for _, l := range e.Levels {
			r.Escalation.Levels = append(r.Escalation.Levels, client.Level{Target: l.Target.ValueString(), After: l.After.ValueString()})
		}
		r.Escalation.Repeat = e.Repeat.ValueInt64()
		r.Escalation.AckTimeout = strPtr(e.AckTimeout)
	}
	if g := m.Grouping; g != nil {
		r.Grouping = &client.Grouping{Window: g.Window.ValueString(), StormIncidents: g.StormIncidents.ValueInt64(), StormWindow: g.StormWindow.ValueString()}
	}
	if n := m.NumberTest; n != nil {
		r.NumberTest = &client.NumberTest{Days: weekOrder(setStrings(ctx, n.Days, diags)), Time: n.Time.ValueString()}
	}
	if h := m.Handset; h != nil {
		r.Handset = &client.Handset{Number: strPtr(h.Number), MediaChain: []client.HandsetStep{}}
		for _, s := range h.MediaChain {
			r.Handset.MediaChain = append(r.Handset.MediaChain, client.HandsetStep{Medium: s.Medium.ValueString(), Wait: s.Wait.ValueString()})
		}
	}
	return r
}

// weekOrder sorts weekdays Monday first.
func weekOrder(days []string) []string {
	out := []string{}
	for _, d := range weekdays {
		for _, x := range days {
			if x == d {
				out = append(out, d)
			}
		}
	}
	return out
}

// read takes the cloud's rotation; prior (plan or state) keeps the
// spelling of durations and time stamps the cloud stored in another, a
// layer's order of people that the cloud continued elsewhere, and the
// handset's number, which the cloud doesn't read back.
func (m *rotationModel) read(team string, r *client.Rotation, prior *rotationModel) {
	if prior == nil {
		prior = &rotationModel{}
	}
	m.ID = types.StringValue(team + "/" + r.Slug)
	m.Team = types.StringValue(team)
	m.Slug = types.StringValue(r.Slug)
	m.Name = types.StringValue(r.Name)
	m.Timezone = types.StringValue(r.Timezone)
	m.Version = types.StringValue(r.Version)
	m.Layers = []layerModel{}
	for i, l := range r.Layers {
		var p layerModel
		if i < len(prior.Layers) {
			p = prior.Layers[i]
		}
		people := types.ListValueMust(types.StringType, toValues(l.People))
		if !p.People.IsNull() && !p.People.IsUnknown() {
			var before []string
			if !p.People.ElementsAs(context.Background(), &before, false).HasError() && cyclic(before, l.People) {
				people = p.People
			}
		}
		layer := layerModel{
			Name: types.StringValue(l.Name), Pattern: types.StringValue(l.Pattern), Length: types.StringPointerValue(l.Length),
			Handover: types.StringPointerValue(l.Handover), HandoverDay: types.Int64PointerValue(l.HandoverDay),
			Mode: types.StringPointerValue(l.Mode), MinOnDuty: types.Int64PointerValue(l.MinOnDuty), MaxDuty: sameDuration(p.MaxDuty, l.MaxDuty),
			People: people, StartsAt: sameTime(p.StartsAt, &l.StartsAt), EndsAt: sameTime(p.EndsAt, l.EndsAt), Anchor: sameTime(p.Anchor, l.Anchor),
			Restrictions: []windowModel{}, CalendarID: types.StringPointerValue(l.CalendarID), Holidays: types.StringPointerValue(l.Holidays),
		}
		if layer.Mode.IsNull() {
			layer.Mode = types.StringValue("one")
		}
		if layer.Holidays.IsNull() {
			layer.Holidays = types.StringValue("uncovered")
		}
		for _, w := range l.Restrictions {
			layer.Restrictions = append(layer.Restrictions, windowModel{Days: setOf(w.Days), From: types.StringValue(w.From), To: types.StringValue(w.To)})
		}
		m.Layers = append(m.Layers, layer)
	}
	esc := &escalationModel{Levels: []levelModel{}, Repeat: types.Int64Value(0), AckTimeout: types.StringNull()}
	if e := r.Escalation; e != nil {
		var p escalationModel
		if prior.Escalation != nil {
			p = *prior.Escalation
		}
		for i, l := range e.Levels {
			after := types.String{}
			if i < len(p.Levels) {
				after = p.Levels[i].After
			}
			esc.Levels = append(esc.Levels, levelModel{Target: types.StringValue(l.Target), After: sameDuration(after, &l.After)})
		}
		esc.Repeat = types.Int64Value(e.Repeat)
		esc.AckTimeout = sameDuration(p.AckTimeout, e.AckTimeout)
	}
	m.Escalation = esc
	g := &groupingModel{Window: types.StringValue(defaultWindow), StormIncidents: types.Int64Value(defaultStormIncidents), StormWindow: types.StringValue(defaultStormWindow)}
	if x := r.Grouping; x != nil {
		var p groupingModel
		if prior.Grouping != nil {
			p = *prior.Grouping
		}
		if x.Window != "" {
			g.Window = sameDuration(p.Window, &x.Window)
		}
		if x.StormWindow != "" {
			g.StormWindow = sameDuration(p.StormWindow, &x.StormWindow)
		}
		if x.StormIncidents != 0 {
			g.StormIncidents = types.Int64Value(x.StormIncidents)
		}
	}
	m.Grouping = g
	m.MinMedia = setOf(r.MinMedia)
	m.GapFallback = setOf(r.GapFallback)
	m.ResolveMessage = types.BoolValue(r.ResolveMessage == nil || *r.ResolveMessage)
	m.NumberTest = nil
	if n := r.NumberTest; n != nil {
		m.NumberTest = &numberTestModel{Days: setOf(n.Days), Time: types.StringValue(n.Time)}
	}
	m.Handset = nil
	if h := r.Handset; h != nil {
		hs := &handsetModel{Number: types.StringNull(), NumberMasked: types.StringValue(h.NumberMasked), MediaChain: []handsetStepModel{}}
		var p handsetModel
		if prior.Handset != nil {
			p = *prior.Handset
			hs.Number = p.Number
		}
		for i, s := range h.MediaChain {
			wait := types.String{}
			if i < len(p.MediaChain) {
				wait = p.MediaChain[i].Wait
			}
			hs.MediaChain = append(hs.MediaChain, handsetStepModel{Medium: types.StringValue(s.Medium), Wait: sameDuration(wait, &s.Wait)})
		}
		m.Handset = hs
	}
}

func toValues(v []string) []attr.Value {
	out := make([]attr.Value, 0, len(v))
	for _, s := range v {
		out = append(out, types.StringValue(s))
	}
	return out
}

func (r *rotationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var m rotationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := m.api(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.c.CreateRotation(ctx, m.Team.ValueString(), body)
	if err != nil {
		apiError(&resp.Diagnostics, "Creating the rotation failed", err)
		return
	}
	prior := m
	m.read(m.Team.ValueString(), out, &prior)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *rotationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var m rotationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	out, err := r.c.GetRotation(ctx, m.Team.ValueString(), m.Slug.ValueString())
	if client.NotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "Reading the rotation failed", err)
		return
	}
	prior := m
	m.read(m.Team.ValueString(), out, &prior)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *rotationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var m, state rotationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &m)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := m.api(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// A layer whose order of people only starts elsewhere is sent in the
	// cloud's order, so the cloud sees no change of its people.
	current, err := r.c.GetRotation(ctx, m.Team.ValueString(), m.Slug.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "Reading the rotation failed", err)
		return
	}
	for i := range body.Layers {
		if i < len(current.Layers) && cyclic(body.Layers[i].People, current.Layers[i].People) {
			body.Layers[i].People = current.Layers[i].People
		}
	}
	out, err := r.c.ReplaceRotation(ctx, m.Team.ValueString(), body, state.Version.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "Changing the rotation failed", err)
		return
	}
	prior := m
	m.read(m.Team.ValueString(), out, &prior)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *rotationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var m rotationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.DeleteRotation(ctx, m.Team.ValueString(), m.Slug.ValueString()); err != nil && !client.NotFound(err) {
		apiError(&resp.Diagnostics, "Deleting the rotation failed", err)
	}
}

func (r *rotationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	team, slug, ok := strings.Cut(req.ID, "/")
	if !ok || !slugRe.MatchString(team) || !slugRe.MatchString(slug) {
		resp.Diagnostics.AddError("Invalid import id", fmt.Sprintf("%q is not team/rotation", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("team"), team)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), slug)...)
}
