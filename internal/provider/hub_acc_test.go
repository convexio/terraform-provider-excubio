package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// provision ends the provisioning of the vendor-run hub name in the
// harness's cloud once it is provisioning, as its installation would
// (crates/ex-e2e ui-cloud's installation cell-1 never connects): failure
// "" enrols it, else it failed with failure as the reason.
func provision(t *testing.T, name, failure string) {
	go func() {
		for range 600 {
			e, err := acc.client.FindHub(ctx, name)
			if err == nil && e != nil && e.State == "provisioning" {
				q := map[string]any{"name": name}
				if failure != "" {
					q["error"] = failure
				}
				body, _ := json.Marshal(q)
				resp, err := http.Post(acc.control+"/hub-provisioned", "application/json", strings.NewReader(string(body)))
				if err != nil || resp.StatusCode != http.StatusNoContent {
					t.Errorf("ending the provisioning of %s: %v %v", name, resp, err)
				}
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Errorf("%s was never provisioning", name)
	}()
}

func vendorHub(name, extra string) string {
	return fmt.Sprintf(`
resource "excubio_hub" "v" {
  name                   = %q
  hosting                = "vendor"
  admin_subject          = "admin-1"
  provisioning_timeout   = "2m"
  watch_rotation         = "ops/primary"
  watch_fallback_numbers = ["+15550100077"]
  %s
}
`, name, extra)
}

// A hub the vendor runs: refused with what belongs to one the customer
// runs, created on the installation without an enrolment token, enrolled
// by its installation while the creation waits, imported by name.
func TestAccVendorHub(t *testing.T) {
	if acc.control == "" && acc.client != nil {
		t.Skip("the provisioning is the harness cloud's (crates/ex-e2e ui-cloud)")
	}
	var id string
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
			{Config: vendorHub("acc-vendor", `enrolment_token_trigger = "1"`), PlanOnly: true, ExpectError: regexp.MustCompile(`No enrolment token for a hub the vendor runs`)},
			{
				Config: `
resource "excubio_hub" "v" {
  name                   = "acc-self"
  host_label             = "acme-self"
  watch_rotation         = "ops/primary"
  watch_fallback_numbers = ["+15550100077"]
}
`,
				PlanOnly: true, ExpectError: regexp.MustCompile(`host_label is for hosting vendor`),
			},
			{Config: vendorHub("acc-vendor", `host_label = "Acme"`), PlanOnly: true, ExpectError: regexp.MustCompile(`DNS label`)},
			{
				PreConfig: func() { provision(t, "acc-vendor", "") },
				Config:    vendorHub("acc-vendor", `host_label = "acme-acc"`),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("excubio_hub.v", "state", "enrolled"),
					resource.TestCheckResourceAttr("excubio_hub.v", "hosting", "vendor"),
					resource.TestCheckResourceAttr("excubio_hub.v", "host_label", "acme-acc"),
					resource.TestCheckResourceAttr("excubio_hub.v", "url", "https://acme-acc.hubs.excubio.example"),
					resource.TestCheckNoResourceAttr("excubio_hub.v", "enrolment_token"),
					resource.TestCheckNoResourceAttr("excubio_hub.v", "provisioning_error"),
					func(s *terraform.State) error {
						id = s.RootModule().Resources["excubio_hub.v"].Primary.ID
						return nil
					},
				),
			},
			{
				ResourceName: "excubio_hub.v", ImportState: true, ImportStateId: "acc-vendor", ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{"watch_fallback_numbers", "admin_subject", "provisioning_timeout"},
			},
		},
	})
}

// A hub whose installation fails to provision it: the creation fails with
// the installation's reason, and the hub stays in the state to be
// replaced or destroyed.
func TestAccVendorHubFailing(t *testing.T) {
	if acc.control == "" && acc.client != nil {
		t.Skip("the provisioning is the harness cloud's (crates/ex-e2e ui-cloud)")
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			PreConfig:   func() { provision(t, "acc-failing", "no room for the hub's schema") },
			Config:      vendorHub("acc-failing", ""),
			ExpectError: regexp.MustCompile(`(?s)provisioning failed.*no room for the hub's schema`),
		}},
	})
}
