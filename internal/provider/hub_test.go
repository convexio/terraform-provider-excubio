package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

// hubConfig is a configuration of excubio_hub with values, every other
// attribute null.
func hubConfig(t *testing.T, values map[string]tftypes.Value) tfsdk.Config {
	t.Helper()
	ctx := context.Background()
	var sr resource.SchemaResponse
	(&hubResource{}).Schema(ctx, resource.SchemaRequest{}, &sr)
	typ := sr.Schema.Type().TerraformType(ctx).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		if v, ok := values[name]; ok {
			vals[name] = v
		} else {
			vals[name] = tftypes.NewValue(at, nil)
		}
	}
	return tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(typ, vals)}
}

// Plan-time: host_label and admin_subject belong to a hub the vendor runs,
// enrolment_token_trigger to one the customer runs.
func TestHubConfigOfEachHosting(t *testing.T) {
	str := func(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	for _, c := range []struct {
		values map[string]tftypes.Value
		errors []string
	}{
		{map[string]tftypes.Value{}, nil},
		{map[string]tftypes.Value{"enrolment_token_trigger": str("1")}, nil},
		{map[string]tftypes.Value{"hosting": str("vendor"), "host_label": str("acme-dc1"), "admin_subject": str("3141")}, nil},
		{map[string]tftypes.Value{"hosting": str("vendor"), "enrolment_token_trigger": str("1")}, []string{"enrolment_token_trigger"}},
		{map[string]tftypes.Value{"host_label": str("acme-dc1"), "admin_subject": str("3141")}, []string{"host_label", "admin_subject"}},
		{map[string]tftypes.Value{"hosting": str("self"), "admin_subject": str("3141")}, []string{"admin_subject"}},
	} {
		var resp resource.ValidateConfigResponse
		(&hubResource{}).ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: hubConfig(t, c.values)}, &resp)
		var got []string
		for _, d := range resp.Diagnostics.Errors() {
			if p, ok := d.(diag.DiagnosticWithPath); ok {
				got = append(got, p.Path().String())
			}
		}
		if len(got) != len(c.errors) {
			t.Errorf("%v: %v", c.values, got)
			continue
		}
		for _, want := range c.errors {
			if !strings.Contains(strings.Join(got, "\n"), want) {
				t.Errorf("%v: no error of %s in %v", c.values, want, got)
			}
		}
	}
	for v, ok := range map[string]bool{"acme-dc1": true, "a": true, "-a": false, "a-": false, "Acme": false, "a.b": false, strings.Repeat("a", 63): true, strings.Repeat("a", 64): false} {
		if hostLabelRe.MatchString(v) != ok {
			t.Errorf("host label %q", v)
		}
	}
}

func TestHostLabelOfTheURL(t *testing.T) {
	u := "https://acme-dc1.hubs.excubio.example"
	if got := hostLabel(&u); got.ValueString() != "acme-dc1" {
		t.Errorf("%s", got)
	}
	if !hostLabel(nil).IsNull() {
		t.Error("a hub the customer runs has none")
	}
	m := hubModel{}
	m.read(&client.Hub{ID: "x", Name: "dc1", State: "enrolled", Hosting: "dedicated", URL: &u})
	if m.Hosting.ValueString() != "vendor" || m.HostLabel.ValueString() != "acme-dc1" || m.ProvisioningTimeout.ValueString() != "30m" {
		t.Errorf("%v %v %v", m.Hosting, m.HostLabel, m.ProvisioningTimeout)
	}
	m.read(&client.Hub{ID: "x", Name: "dc1", State: "not_enrolled", Hosting: "self"})
	if m.Hosting.ValueString() != "self" || !m.HostLabel.IsNull() {
		t.Errorf("%v %v", m.Hosting, m.HostLabel)
	}
}

// Creating a vendor-run hub waits while it is provisioning: it ends
// enrolled, failed with the installation's reason, or at the timeout.
func TestCreateWaitsForTheProvisioning(t *testing.T) {
	old := provisionPoll
	provisionPoll = 10 * time.Millisecond
	defer func() { provisionPoll = old }()
	var reads atomic.Int32
	end := "enrolled"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state := "provisioning"
		if reads.Add(1) > 2 {
			state = end
		}
		h := map[string]any{"id": "01a1d275-aa77-7227-b5fc-3d47535c21b5", "name": "dc1", "state": state, "hosting": "shared", "url": "https://acme-dc1.hubs.excubio.example"}
		if state == "failed" {
			h["provisioning_error"] = "the database refused the hub's schema"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(h)
	}))
	defer srv.Close()
	c, err := client.New(srv.URL, "exk_t", "t")
	if err != nil {
		t.Fatal(err)
	}
	r := &hubResource{c: c}
	start := &client.Hub{ID: "01a1d275-aa77-7227-b5fc-3d47535c21b5", State: "provisioning"}
	e, err := r.waitProvisioned(context.Background(), start, "1m")
	if err != nil || e.State != "enrolled" || reads.Load() != 3 {
		t.Errorf("%v %v after %d reads", e, err, reads.Load())
	}
	reads.Store(0)
	end = "failed"
	e, err = r.waitProvisioned(context.Background(), start, "1m")
	if err != nil || e.State != "failed" || e.ProvisioningError == nil || *e.ProvisioningError != "the database refused the hub's schema" {
		t.Errorf("%v %v", e, err)
	}
	reads.Store(-1000)
	e, err = r.waitProvisioned(context.Background(), start, "0s")
	if err == nil || e.State != "provisioning" || !strings.Contains(err.Error(), "provisioning_timeout") {
		t.Errorf("%v %v", e, err)
	}
}
