package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const owner = "00000000-0000-0000-0000-000000000001"

func TestHubTokenValidation(t *testing.T) {
	server, _ := factories["excubio"]()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil || schemas.EphemeralResourceSchemas[tokenType] == nil {
		t.Fatalf("missing ephemeral token schema: %v", err)
	}
	sensitive := false
	for _, a := range schemas.EphemeralResourceSchemas[tokenType].Block.Attributes {
		if a.Name == "token" {
			sensitive = a.Sensitive && a.Computed
		}
	}
	if !sensitive {
		t.Error("token must be a sensitive result")
	}
	const base = `{"service_account_id":"` + owner + `","name":"bot",`
	for config, valid := range map[string]bool{
		`{"service_account_id":"invalid","name":"bot","roles":["viewer"]}`:           false,
		base + `"roles":["viewer","approver","responder","author"]}`:                 true,
		base + `"scopes":["metrics","tickets"],"expires_at":"2030-01-01T00:00:00Z"}`: true,
		base + `"roles":null}`:                                           false,
		base + `"roles":[]}`:                                             false,
		base + `"scopes":[]}`:                                            false,
		base + `"scopes":[null]}`:                                        false,
		base + `"roles":["viewer"],"scopes":["tickets"]}`:                false,
		base + `"roles":["viewer","admin"]}`:                             false,
		base + `"roles":["secret-admin"]}`:                               false,
		base + `"roles":["operator"]}`:                                   false,
		base + `"scopes":["config"]}`:                                    false,
		base + `"roles":["viewer"],"expires_at":"2030-02-30T00:00:00Z"}`: false,
	} {
		resp, err := server.ValidateEphemeralResourceConfig(ctx, &tfprotov6.ValidateEphemeralResourceConfigRequest{TypeName: tokenType, Config: &tfprotov6.DynamicValue{JSON: []byte(config)}})
		if err != nil || (len(resp.Diagnostics) == 0) != valid {
			t.Errorf("ephemeral %s: %v %v", config, resp.Diagnostics, err)
		}
		resResp, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: tokenType, Config: &tfprotov6.DynamicValue{JSON: []byte(config)}})
		if err != nil || (len(resResp.Diagnostics) == 0) != valid {
			t.Errorf("resource %s: %v %v", config, resResp.Diagnostics, err)
		}
	}
}

func TestHubTokenLifecycle(t *testing.T) {
	tokenID := func(n int) string { return fmt.Sprintf("00000000-0000-0000-0001-%012d", n) }
	var opens, closes int
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/tokens":
			opens++
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, `{"id":%q,"token":"one-time-%d","created_at":"2026-01-01T00:00:00Z"}`, tokenID(opens), opens)
		case "DELETE /api/v1/tokens/" + tokenID(closes+1):
			closes++
			if closes == 3 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Error("unexpected token request")
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer hub.Close()
	server, _ := factories["excubio"]()
	cfg := fmt.Sprintf(`{"hub_endpoint":%q,"hub_token":"exk_test"}`, hub.URL)
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &tfprotov6.DynamicValue{JSON: []byte(cfg)}})
	if err != nil || len(configured.Diagnostics) != 0 {
		t.Fatal("Hub configuration failed")
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for i, version := range []string{"a", "b", "b"} {
		id := tokenID(i + 1)
		config := fmt.Sprintf(`{"service_account_id":%q,"name":"bot","roles":["viewer"],"token_version":%q}`, owner, version)
		open, err := server.OpenEphemeralResource(ctx, &tfprotov6.OpenEphemeralResourceRequest{TypeName: tokenType, Config: &tfprotov6.DynamicValue{JSON: []byte(config)}})
		if err != nil || len(open.Diagnostics) != 0 || open.Result == nil {
			t.Fatal("token open failed")
		}
		var private map[string][]byte
		if json.Unmarshal(open.Private, &private) != nil || len(private) != 1 || string(private["id"]) != fmt.Sprintf("%q", id) {
			t.Fatal("only the token ID should reach Close")
		}
		value, err := open.Result.Unmarshal(schemas.EphemeralResourceSchemas[tokenType].ValueType())
		var result map[string]tftypes.Value
		var token string
		if err != nil || value.As(&result) != nil || result["token"].As(&token) != nil || token != fmt.Sprintf("one-time-%d", i+1) {
			t.Fatal("expected a fresh ephemeral token")
		}
		closeResp, err := server.CloseEphemeralResource(ctx, &tfprotov6.CloseEphemeralResourceRequest{TypeName: tokenType, Private: open.Private})
		if err != nil || closes != i+1 {
			t.Fatal("missing token revocation")
		}
		if i == 2 {
			if len(closeResp.Diagnostics) != 1 || !strings.Contains(closeResp.Diagnostics[0].Summary, id) {
				t.Fatal("expected the token ID for manual revocation")
			}
		} else if len(closeResp.Diagnostics) != 0 {
			t.Fatal("unexpected revocation error")
		}
	}
}
