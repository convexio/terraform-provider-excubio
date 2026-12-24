package provider

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

// The API document's constraints that plans check before any call.
var (
	slugRe     = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)
	uuidRe     = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	durationRe = regexp.MustCompile(`^[0-9]+[smhd]$`)
	hhmmRe     = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)
	e164Re     = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
	trimmedRe  = regexp.MustCompile(`^\S(.*\S)?$`)
	mailRe     = regexp.MustCompile(`^[^\x00-\x1f\x7f]*@[^\x00-\x1f\x7f]*$`)
	// A glob over team/rotation of a hub's allowlist.
	globRe = regexp.MustCompile(`^[a-z0-9*-]+/[a-z0-9*-]+$`)
	// team/rotation.
	teamRotationRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?/[a-z0-9]([a-z0-9-]{0,62}[a-z0-9])?$`)
	// A custom layer's length and an escalation level's target.
	lengthRe = regexp.MustCompile(`^[0-9]+[dh]$`)
	targetRe = regexp.MustCompile(`^(on-call|next-in-layer|rotation:([a-z0-9-]+/)?[a-z0-9-]+|person:[0-9a-f-]{36})$`)
	weekdays = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}
)

func slugValidator() validator.String {
	return stringvalidator.RegexMatches(slugRe, "a-z, 0-9 and -, 1 to 64 characters, not starting or ending with -")
}

func uuidValidator() validator.String {
	return stringvalidator.RegexMatches(uuidRe, "a UUID in lower case")
}

func durationValidator() validator.String {
	return stringvalidator.RegexMatches(durationRe, "a number with a unit s, m, h or d, such as 15m")
}

func hhmmValidator() validator.String {
	return stringvalidator.RegexMatches(hhmmRe, "a local time HH:MM")
}

func trimmedValidator() validator.String {
	return stringvalidator.RegexMatches(trimmedRe, "not empty, without leading or trailing white space")
}

// durationSeconds parses <digits><unit> (s, m, h, d) as the cloud does.
func durationSeconds(s string) (int64, bool) {
	if !durationRe.MatchString(s) {
		return 0, false
	}
	n, err := strconv.ParseInt(s[:len(s)-1], 10, 64)
	if err != nil {
		return 0, false
	}
	return n * map[byte]int64{'s': 1, 'm': 60, 'h': 3600, 'd': 86400}[s[len(s)-1]], true
}

// durationWithin validates a duration's range in seconds.
type durationWithin struct{ min, max int64 }

func (d durationWithin) Description(context.Context) string {
	return fmt.Sprintf("a duration from %ds to %ds", d.min, d.max)
}
func (d durationWithin) MarkdownDescription(ctx context.Context) string { return d.Description(ctx) }
func (d durationWithin) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	s, ok := durationSeconds(req.ConfigValue.ValueString())
	if !ok {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid duration", fmt.Sprintf("%q is not a number with a unit s, m, h or d, such as 15m", req.ConfigValue.ValueString()))
		return
	}
	if s < d.min || s > d.max {
		resp.Diagnostics.AddAttributeError(req.Path, "Duration out of range", fmt.Sprintf("%q: %s", req.ConfigValue.ValueString(), human(d.min, d.max)))
	}
}

func human(lo, hi int64) string {
	f := func(s int64) string {
		switch {
		case s == 0:
			return "0"
		case s%86400 == 0:
			return fmt.Sprintf("%dd", s/86400)
		case s%3600 == 0:
			return fmt.Sprintf("%dh", s/3600)
		case s%60 == 0:
			return fmt.Sprintf("%dm", s/60)
		}
		return fmt.Sprintf("%ds", s)
	}
	return "from " + f(lo) + " to " + f(hi)
}

// rfc3339Validator checks a time stamp with an offset.
type rfc3339Validator struct{}

func (rfc3339Validator) Description(context.Context) string {
	return "an RFC 3339 time stamp with an offset"
}
func (v rfc3339Validator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }
func (rfc3339Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := time.Parse(time.RFC3339, req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid time stamp", fmt.Sprintf("%q is not an RFC 3339 time stamp such as 2026-11-02T09:00:00+01:00", req.ConfigValue.ValueString()))
	}
}

// configured returns the Cloud client; nil before the provider is
// configured.
func configured(data any, diags *diag.Diagnostics) *client.Client {
	if data == nil {
		return nil
	}
	c, ok := data.(apiClients)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("Expected Excubio clients, got %T", data))
	} else if c.cloud == nil {
		diags.AddError("Missing Cloud configuration", "Set endpoint and token for Cloud resources and data sources.")
	}
	return c.cloud
}

// apiError adds an error of the API with its message.
func apiError(diags *diag.Diagnostics, what string, err error) {
	diags.AddError(what, err.Error())
}

// Conversions between the API's optional values and the framework's.

func strPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

func intPtr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	i := v.ValueInt64()
	return &i
}

func toStrings(v []types.String) []string {
	out := make([]string, 0, len(v))
	for _, s := range v {
		out = append(out, s.ValueString())
	}
	return out
}

func stringValues(v []string) []types.String {
	out := make([]types.String, 0, len(v))
	for _, s := range v {
		out = append(out, types.StringValue(s))
	}
	return out
}

func setOf(v []string) types.Set {
	elems := make([]attr.Value, 0, len(v))
	for _, s := range v {
		elems = append(elems, types.StringValue(s))
	}
	return types.SetValueMust(types.StringType, elems)
}

func setStrings(ctx context.Context, v types.Set, diags *diag.Diagnostics) []string {
	out := []string{}
	if v.IsNull() || v.IsUnknown() {
		return out
	}
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return out
}

// sameDuration keeps the prior spelling of a duration the cloud stored in
// another (8h read back as 480m).
func sameDuration(prior types.String, api *string) types.String {
	if api == nil {
		return types.StringNull()
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		a, ok1 := durationSeconds(prior.ValueString())
		b, ok2 := durationSeconds(*api)
		if ok1 && ok2 && a == b {
			return prior
		}
	}
	return types.StringValue(*api)
}

// sameTime keeps the prior spelling of a time stamp the cloud read back in
// UTC.
func sameTime(prior types.String, api *string) types.String {
	if api == nil {
		return types.StringNull()
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		a, err1 := time.Parse(time.RFC3339Nano, prior.ValueString())
		b, err2 := time.Parse(time.RFC3339Nano, *api)
		if err1 == nil && err2 == nil && a.Equal(b) {
			return prior
		}
	}
	return types.StringValue(*api)
}

// cyclic reports whether b is a rotation of a: the same order starting
// elsewhere, as the cloud stores a layer's people after their change
// (it continues from the person on call).
func cyclic(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	for start := range b {
		if b[start] != a[0] {
			continue
		}
		same := true
		for i := range a {
			if a[i] != b[(start+i)%len(b)] {
				same = false
				break
			}
		}
		if same {
			return true
		}
	}
	return false
}
