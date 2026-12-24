package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/convexio/terraform-provider-excubio/internal/client"
)

var ctx = context.Background()

// people declares the two people of the tests as excubio_person.a and .b.
func people() string {
	return fmt.Sprintf(`
data "excubio_person" "a" { email = %q }
data "excubio_person" "b" { email = %q }
`, acc.people[0], acc.people[1])
}

// expect plans the action for a drift that a step's PreConfig made.
func expect(address string, action plancheck.ResourceActionType) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, action)}}
}

func TestAccTeam(t *testing.T) {
	team := func(name, mail string) string {
		return fmt.Sprintf(`
resource "excubio_team" "t" {
  slug = "acc-team"
  name = %q
  %s
}`, name, mail)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if _, err := acc.client.GetTeam(ctx, "acc-team"); !client.NotFound(err) {
				return fmt.Errorf("the team is still there: %v", err)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: team("Network", ""), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("excubio_team.t", "id", "acc-team"),
				resource.TestCheckResourceAttr("excubio_team.t", "name", "Network"),
				resource.TestCheckNoResourceAttr("excubio_team.t", "mail"),
			)},
			{Config: team("Network Operations", `mail = "noc@example.com"`), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("excubio_team.t", "name", "Network Operations"),
				resource.TestCheckResourceAttr("excubio_team.t", "mail", "noc@example.com"),
			)},
			{ResourceName: "excubio_team.t", ImportState: true, ImportStateId: "acc-team", ImportStateVerify: true},
			// Drift: renamed in the cloud, then deleted there.
			{
				PreConfig: func() {
					mail := "noc@example.com"
					if _, err := acc.client.UpdateTeam(ctx, client.Team{Slug: "acc-team", Name: "Renamed", Mail: &mail}); err != nil {
						t.Fatal(err)
					}
				},
				Config:           team("Network Operations", `mail = "noc@example.com"`),
				ConfigPlanChecks: expect("excubio_team.t", plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckResourceAttr("excubio_team.t", "name", "Network Operations"),
			},
			{
				PreConfig: func() {
					if err := acc.client.DeleteTeam(ctx, "acc-team"); err != nil {
						t.Fatal(err)
					}
				},
				Config:           team("Network Operations", `mail = "noc@example.com"`),
				ConfigPlanChecks: expect("excubio_team.t", plancheck.ResourceActionCreate),
			},
			// The API's refusal comes with its code.
			{Config: team("Network Operations", "") + `
resource "excubio_team" "dup" {
  slug = "acc-team"
  name = "Same slug"
}`, ExpectError: regexp.MustCompile(`request\.duplicate`)},
		},
	})
}

func TestAccTeamMembers(t *testing.T) {
	members := func(roleA, b string) string {
		return people() + fmt.Sprintf(`
resource "excubio_team" "t" {
  slug = "acc-members"
  name = "Members"
}
resource "excubio_team_members" "m" {
  team = excubio_team.t.slug
  members = [
    { person_id = data.excubio_person.a.id, role = %q },
    %s
  ]
}`, roleA, b)
	}
	both := members("team-admin", `{ person_id = data.excubio_person.b.id, role = "member" }`)
	roles := func() map[string]string {
		team, err := acc.client.GetTeam(ctx, "acc-members")
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, m := range team.Members {
			out[m.PersonID] = m.Role
		}
		return out
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: both, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("excubio_team_members.m", "members.#", "2"),
				resource.TestCheckTypeSetElemNestedAttrs("excubio_team_members.m", "members.*", map[string]string{"role": "team-admin"}),
			)},
			{Config: members("rotation-manager", ""), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("excubio_team_members.m", "members.#", "1"),
				resource.TestCheckTypeSetElemNestedAttrs("excubio_team_members.m", "members.*", map[string]string{"role": "rotation-manager"}),
				func(*terraform.State) error {
					if n := len(roles()); n != 1 {
						return fmt.Errorf("the team has %d members", n)
					}
					return nil
				},
			)},
			{ResourceName: "excubio_team_members.m", ImportState: true, ImportStateId: "acc-members", ImportStateVerify: true},
			// Drift: a member added and a role changed in the cloud.
			{
				PreConfig: func() {
					b, err := acc.client.FindPerson(ctx, acc.people[1])
					if err != nil {
						t.Fatal(err)
					}
					a, err := acc.client.FindPerson(ctx, acc.people[0])
					if err != nil {
						t.Fatal(err)
					}
					if _, err := acc.client.SetTeamMembers(ctx, "acc-members", []client.MemberRole{{PersonID: a.ID, Role: "member"}, {PersonID: b.ID, Role: "member"}}); err != nil {
						t.Fatal(err)
					}
				},
				Config:           members("rotation-manager", ""),
				ConfigPlanChecks: expect("excubio_team_members.m", plancheck.ResourceActionUpdate),
				Check: func(*terraform.State) error {
					r := roles()
					if len(r) != 1 {
						return fmt.Errorf("members %v", r)
					}
					return nil
				},
			},
			// Without the resource the team keeps no member added by hand.
			{Config: people() + `
resource "excubio_team" "t" {
  slug = "acc-members"
  name = "Members"
}`, Check: func(*terraform.State) error {
				if r := roles(); len(r) != 0 {
					return fmt.Errorf("members left: %v", r)
				}
				return nil
			}},
		},
	})
}

// rotationConfig is a team with both people and its rotation; layer is
// the rotation's layers and rest its other attributes.
func rotationConfig(layers, rest string) string {
	return people() + fmt.Sprintf(`
resource "excubio_team" "t" {
  slug = "acc-rot"
  name = "Rotations"
}
resource "excubio_team_members" "m" {
  team = excubio_team.t.slug
  members = [
    { person_id = data.excubio_person.a.id, role = "team-admin" },
    { person_id = data.excubio_person.b.id, role = "member" },
  ]
}
resource "excubio_rotation" "r" {
  team     = excubio_team_members.m.team
  slug     = "primary"
  name     = "Primary"
  timezone = "Europe/Berlin"
  layers   = [%s]
  %s
}`, layers, rest)
}

const weekly = `{
    name         = "weekly"
    pattern      = "weekly"
    handover     = "09:00"
    handover_day = 1
    starts_at    = "2026-11-02T09:00:00+01:00"
    people       = [data.excubio_person.a.id, data.excubio_person.b.id]
  }`

func TestAccRotation(t *testing.T) {
	updated := `{
    name         = "weekly"
    pattern      = "weekly"
    handover     = "09:00"
    handover_day = 1
    starts_at    = "2026-11-02T09:00:00+01:00"
    people       = [data.excubio_person.b.id]
    restrictions = [{ days = ["sat", "sun"], from = "08:00", to = "20:00" }]
  }, {
    name      = "nights"
    pattern   = "custom"
    length    = "12h"
    mode      = "all"
    starts_at = "2026-11-02T21:00:00+01:00"
    ends_at   = "2027-01-01T00:00:00+01:00"
    people    = [data.excubio_person.a.id]
  }`
	rest := `
  escalation = {
    levels      = [{ target = "on-call", after = "15m" }, { target = "rotation:ops/primary", after = "1h" }]
    repeat      = 1
    ack_timeout = "8h"
  }
  grouping        = { window = "1h" }
  min_media       = ["sms"]
  gap_fallback    = [data.excubio_person.a.id]
  resolve_message = false
  number_test     = { days = ["wed", "mon"], time = "10:00" }
  handset = {
    number      = "+15550100042"
    media_chain = [{ medium = "sms" }, { medium = "voice", wait = "5m" }]
  }`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if _, err := acc.client.GetRotation(ctx, "acc-rot", "primary"); !client.NotFound(err) {
				return fmt.Errorf("the rotation is still there: %v", err)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: rotationConfig(weekly, ""), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("excubio_rotation.r", "id", "acc-rot/primary"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "version", "1"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "layers.0.anchor", "2026-11-02T09:00:00+01:00"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "layers.0.mode", "one"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "escalation.repeat", "0"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "grouping.window", "10m"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "resolve_message", "true"),
			)},
			// A person who isn't a member is refused with the API's code.
			{Config: rotationConfig(weekly, `gap_fallback = ["01a1d275-aa77-7227-b5fc-3d47535c21b5"]`), ExpectError: regexp.MustCompile(`rotation\.not_member`)},
			// The plan refuses what the API document doesn't allow.
			{Config: rotationConfig(`{
    name = "x", pattern = "custom", handover = "09:00", starts_at = "2026-11-02T09:00:00+01:00", people = []
  }`, ""), PlanOnly: true, ExpectError: regexp.MustCompile(`A custom pattern has a length`)},
			{Config: rotationConfig(weekly, `escalation = { levels = [{ target = "on-call", after = "2d" }] }`), PlanOnly: true, ExpectError: regexp.MustCompile(`from 1m to 1d`)},
			// A person leaves the first layer, which re-anchors it at the
			// current shift; a second layer, escalation, grouping, a number
			// test and a handset.
			{Config: rotationConfig(updated, rest), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("excubio_rotation.r", "version", "2"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "layers.#", "2"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "layers.1.anchor", "2026-11-02T21:00:00+01:00"),
				resource.TestMatchResourceAttr("excubio_rotation.r", "layers.0.anchor", regexp.MustCompile(`^20[0-9-]+T08:00:00Z$`)),
				resource.TestCheckResourceAttr("excubio_rotation.r", "layers.0.people.#", "1"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "escalation.levels.1.after", "1h"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "grouping.storm_incidents", "3"),
				resource.TestMatchResourceAttr("excubio_rotation.r", "handset.number_masked", regexp.MustCompile(`^\+•+042$`)),
				func(*terraform.State) error {
					r, err := acc.client.GetRotation(ctx, "acc-rot", "primary")
					if err != nil {
						return err
					}
					if r.Handset == nil || len(r.Handset.MediaChain) != 2 || r.Escalation.AckTimeout == nil || *r.Escalation.AckTimeout != "8h" {
						return fmt.Errorf("stored %+v", r)
					}
					return nil
				},
			)},
			{
				ResourceName: "excubio_rotation.r", ImportState: true, ImportStateId: "acc-rot/primary", ImportStateVerify: true,
				// The cloud doesn't read the number back and spells times in UTC.
				ImportStateVerifyIgnore: []string{"handset.number", "layers.0.starts_at", "layers.0.anchor", "layers.1.starts_at", "layers.1.ends_at", "layers.1.anchor"},
			},
			// Drift: renamed and its escalation changed in the cloud.
			{
				PreConfig: func() {
					r, err := acc.client.GetRotation(ctx, "acc-rot", "primary")
					if err != nil {
						t.Fatal(err)
					}
					r.Name = "Changed in the UI"
					r.Escalation.Levels = r.Escalation.Levels[:1]
					r.Handset.Number = nil
					if _, err := acc.client.ReplaceRotation(ctx, "acc-rot", *r, r.Version); err != nil {
						t.Fatal(err)
					}
				},
				Config:           rotationConfig(updated, rest),
				ConfigPlanChecks: expect("excubio_rotation.r", plancheck.ResourceActionUpdate),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("excubio_rotation.r", "name", "Primary"),
					resource.TestCheckResourceAttr("excubio_rotation.r", "escalation.levels.#", "2"),
				),
			},
			// Back to one layer and the defaults.
			{Config: rotationConfig(weekly, ""), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("excubio_rotation.r", "layers.#", "1"),
				resource.TestCheckNoResourceAttr("excubio_rotation.r", "handset"),
				resource.TestCheckResourceAttr("excubio_rotation.r", "escalation.levels.#", "0"),
			)},
		},
	})
}

func TestAccHub(t *testing.T) {
	hub := func(rotations, trigger string) string {
		// The harness's rotation: one a hub names can't be deleted, even
		// after the hub is decommissioned.
		return fmt.Sprintf(`
resource "excubio_hub" "e" {
  name                    = "acc-dc1"
  watch_rotation          = "ops/primary"
  watch_fallback_numbers  = ["+15550100077"]
  rotations               = [%s]
  enrolment_token_trigger = %q
}
data "excubio_tenant" "t" {}
`, rotations, trigger)
	}
	var id, token string
	saved := func(s *terraform.State) error {
		r := s.RootModule().Resources["excubio_hub.e"].Primary
		id, token = r.ID, r.Attributes["enrolment_token"]
		return nil
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if id == "" {
				return nil
			}
			e, err := acc.client.GetHub(ctx, id)
			if err != nil {
				return err
			}
			if e.DecommissionedAt == nil {
				return fmt.Errorf("the hub is not decommissioned")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: hub(`"acc-rot/*"`, "1"), Check: resource.ComposeTestCheckFunc(
				resource.TestMatchResourceAttr("excubio_hub.e", "enrolment_token", regexp.MustCompile(`^exe_`)),
				resource.TestCheckResourceAttrSet("excubio_hub.e", "enrolment_token_expires_at"),
				resource.TestCheckResourceAttr("excubio_hub.e", "watch_rotation", "ops/primary"),
				resource.TestCheckNoResourceAttr("excubio_hub.e", "version"),
				resource.TestCheckTypeSetElemAttr("data.excubio_tenant.t", "contact_calling_codes.*", "1"),
				resource.TestCheckResourceAttr("data.excubio_tenant.t", "person_reporting", "aggregated"),
				saved,
			)},
			{Config: hub(`"Not a glob"`, "2"), PlanOnly: true, ExpectError: regexp.MustCompile(`glob over team/rotation`)},
			// The allowlist changes; the token stays until the trigger does.
			{Config: hub(`"acc-rot/*", "ops/primary"`, "1"), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("excubio_hub.e", "rotations.#", "2"),
				func(s *terraform.State) error {
					if s.RootModule().Resources["excubio_hub.e"].Primary.Attributes["enrolment_token"] != token {
						return fmt.Errorf("the token changed")
					}
					return nil
				},
			)},
			{Config: hub(`"acc-rot/*", "ops/primary"`, "2"), Check: func(s *terraform.State) error {
				if now := s.RootModule().Resources["excubio_hub.e"].Primary.Attributes["enrolment_token"]; now == token || now == "" {
					return fmt.Errorf("no new token")
				}
				return nil
			}},
			{
				ResourceName: "excubio_hub.e", ImportState: true, ImportStateId: "acc-dc1", ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"watch_fallback_numbers", "enrolment_token", "enrolment_token_expires_at", "enrolment_token_trigger"},
			},
			// Drift: the allowlist changed in the cloud.
			{
				PreConfig: func() {
					if _, err := acc.client.UpdateHub(ctx, id, client.HubChange{Rotations: []string{}}); err != nil {
						t.Fatal(err)
					}
				},
				Config:           hub(`"acc-rot/*", "ops/primary"`, "2"),
				ConfigPlanChecks: expect("excubio_hub.e", plancheck.ResourceActionUpdate),
				Check:            resource.TestCheckResourceAttr("excubio_hub.e", "rotations.#", "2"),
			},
		},
	})
}

// The example of the documentation plans against the cloud (examples/tenant).
func TestAccExample(t *testing.T) {
	main, err := os.ReadFile("../../examples/tenant/main.tf")
	if err != nil {
		t.Fatal(err)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: string(main),
			ConfigVariables: config.Variables{
				"lead":                   config.StringVariable(acc.people[0]),
				"responder":              config.StringVariable(acc.people[1]),
				"first_admin_subject":    config.StringVariable("admin-1"),
				"watch_fallback_numbers": config.ListVariable(config.StringVariable("+15550100077")),
			},
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
		}},
	})
}

func TestAccHubAccess(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("requires OpenTofu and ui-hub")
	}
	var h sandbox
	if err := h.start("ui-hub"); err != nil {
		t.Fatal(err)
	}
	defer h.stop()
	token, err := h.token("token", map[string]any{"roles": []string{"admin"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvHubEndpoint, h.URL)
	t.Setenv(EnvHubToken, token)
	hub, err := client.New(h.URL, token, "acceptance-test")
	if err != nil {
		t.Fatal(err)
	}
	const account = "excubio_hub_service_account.bot"
	checkClosed := func(state *terraform.State) error {
		raw, err := json.Marshal(state)
		if err != nil || bytes.Contains(raw, []byte("exk_")) {
			return fmt.Errorf("expected state without Hub credentials")
		}
		id := state.RootModule().Resources[account].Primary.ID
		for _, revoked := range []string{"false", "true"} {
			var page struct{ Items []client.ServiceAccountToken }
			query := url.Values{"user": {id}, "revoked": {revoked}}
			if err := hub.Get(ctx, "/api/v1/tokens", query, &page); err != nil {
				return err
			}
			if (len(page.Items) > 0) != (revoked == "true") {
				return fmt.Errorf("expected only revoked tokens for the test account (revoked=%s)", revoked)
			}
		}
		return nil
	}
	const binding = "excubio_hub_role_binding.annotate"
	const managedToken = "excubio_hub_service_account_token.persistent"
	const config = `
resource "excubio_hub_service_account" "bot" { display_name = "Annotator" }
resource "excubio_hub_role_binding" "annotate" {
  user_id = excubio_hub_service_account.bot.id
  role = %q
  scope_team = "ops"
  %s
}
resource "excubio_hub_role_binding" "review" {
  idp_group = "reviewers"
  role = "approver"
}`
	managedCfg := func(ver string) string {
		return fmt.Sprintf(config, "responder", "") + fmt.Sprintf(`
resource "excubio_hub_service_account_token" "persistent" {
  service_account_id = excubio_hub_service_account.bot.id
  name               = "persistent annotator"
  roles              = ["responder"]
  token_version      = %q
  depends_on         = [excubio_hub_role_binding.annotate]
}`, ver)
	}
	var firstTokenID string
	checkActiveToken := func(state *terraform.State) error {
		rs := state.RootModule().Resources[managedToken]
		if rs == nil || rs.Primary.ID == "" || rs.Primary.Attributes["token"] == "" {
			return fmt.Errorf("expected persistent token value in state")
		}
		if firstTokenID == "" {
			firstTokenID = rs.Primary.ID
		}
		c, err := client.New(h.URL, rs.Primary.Attributes["token"], "acceptance-test-sa")
		if err != nil {
			return err
		}
		var page struct{ Items []any }
		return c.Get(ctx, "/api/v1/alerts", url.Values{"limit": {"1"}}, &page)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			// The account ID defers Open until apply. Without a dependent
			// resource OpenTofu prunes the token even with its postcondition.
			{Config: fmt.Sprintf(config, "responder", "depends_on = [ephemeral.excubio_hub_service_account_token.bot]") + `
ephemeral "excubio_hub_service_account_token" "bot" {
  service_account_id = excubio_hub_service_account.bot.id
  name               = "test metrics"
  scopes             = ["metrics"]
  token_version      = "1"

  lifecycle {
    postcondition {
      condition     = length(self.token) > 0
      error_message = "Expected a one-time token."
    }
  }
}`, Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrSet(account, "created_at"),
				checkClosed,
				resource.TestCheckResourceAttrPair(binding, "user_id", account, "id"),
				resource.TestCheckResourceAttr(binding, "state", "active"),
				resource.TestCheckResourceAttr("excubio_hub_role_binding.review", "state", "pending"),
			)},
			{ResourceName: account, ImportState: true, ImportStateVerify: true},
			{ResourceName: binding, ImportState: true, ImportStateVerify: true},
			// Persistent managed token stays usable after apply, rotates on token_version,
			// and recreates if revoked outside OpenTofu.
			{Config: managedCfg("1"), Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttrSet(managedToken, "id"),
				resource.TestCheckResourceAttrSet(managedToken, "created_at"),
				checkActiveToken,
			)},
			{
				Config:           managedCfg("2"),
				ConfigPlanChecks: expect(managedToken, plancheck.ResourceActionDestroyBeforeCreate),
				Check: resource.ComposeTestCheckFunc(
					checkActiveToken,
					func(state *terraform.State) error {
						newID := state.RootModule().Resources[managedToken].Primary.ID
						if newID == firstTokenID {
							return fmt.Errorf("expected rotation to mint a new token ID")
						}
						saID := state.RootModule().Resources[account].Primary.ID
						if _, err := hub.GetServiceAccountToken(ctx, saID, firstTokenID); !client.NotFound(err) {
							return fmt.Errorf("expected previous token %s to be revoked, got %v", firstTokenID, err)
						}
						firstTokenID = newID
						return nil
					},
				),
			},
			{
				PreConfig: func() {
					if err := hub.RevokeServiceAccountToken(ctx, firstTokenID); err != nil {
						t.Fatal(err)
					}
				},
				Config:           managedCfg("2"),
				ConfigPlanChecks: expect(managedToken, plancheck.ResourceActionCreate),
				Check:            checkActiveToken,
			},
			{
				ResourceName: managedToken,
				ImportState:  true,
				ImportStateIdFunc: func(state *terraform.State) (string, error) {
					return state.RootModule().Resources[account].Primary.ID + "/" + state.RootModule().Resources[managedToken].Primary.ID, nil
				},
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"token", "token_version"},
			},
			{Config: fmt.Sprintf(config, "viewer", ""), ConfigPlanChecks: expect(binding, plancheck.ResourceActionDestroyBeforeCreate)},
		},
	})
	var failures []string
	if err := getJSON(h.Control+"/conformance", &failures); err != nil || len(failures) != 0 {
		t.Fatalf("Hub OpenAPI conformance: %v %v", err, failures)
	}
}
