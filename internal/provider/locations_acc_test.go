package provider

import (
	"fmt"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

// The acceptance instance needs the active locations ffm, hel, nbg and ash and
// a plan with at least four monitoring locations (Team or higher).

func testAccServiceLocationsConfig(settings string) string {
	return fmt.Sprintf(`
resource "livck_service" "test" {
  name       = "tfacc-service-locations"
  check_type = "http"
  target     = "https://example.com"

  settings = {
    interval_seconds = 60
%s
  }
}`, settings)
}

// Own locations with reserves in rank order, a new order, reserves removed and
// declared empty, and finally back to the organization's locations. Each step
// must apply cleanly and leave an empty follow-up plan.
func TestAccServiceResource_locations(t *testing.T) {
	empty := resource.TestStep{RefreshState: true, ExpectNonEmptyPlan: false}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccServiceLocationsConfig(`    assigned_probes = ["ffm", "hel"]
    reserve_probes  = ["nbg", "ash"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("livck_service.test", "settings.reserve_probes.#", "2"),
					resource.TestCheckResourceAttr("livck_service.test", "settings.reserve_probes.0", "nbg"),
					resource.TestCheckResourceAttr("livck_service.test", "settings.reserve_probes.1", "ash"),
				),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			empty,
			{
				Config: testAccServiceLocationsConfig(`    assigned_probes = ["ffm", "hel"]
    reserve_probes  = ["ash", "nbg"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("livck_service.test", "settings.reserve_probes.0", "ash"),
					resource.TestCheckResourceAttr("livck_service.test", "settings.reserve_probes.1", "nbg"),
				),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			{
				Config:           testAccServiceLocationsConfig(`    assigned_probes = ["ffm", "hel"]`),
				Check:            resource.TestCheckNoResourceAttr("livck_service.test", "settings.reserve_probes"),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			empty,
			{
				Config: testAccServiceLocationsConfig(`    assigned_probes = ["ffm", "hel"]
    reserve_probes  = []`),
				Check:            resource.TestCheckResourceAttr("livck_service.test", "settings.reserve_probes.#", "0"),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			empty,
			{
				Config:           testAccServiceLocationsConfig(`    assigned_probes = []`),
				Check:            resource.TestCheckResourceAttr("livck_service.test", "settings.assigned_probes.#", "0"),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			empty,
			{
				// Removing the attribute goes back to the organization's locations. It used
				// to leave the own list in place and fail the post-apply check.
				Config: testAccServiceLocationsConfig(``),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("livck_service.test", "settings.assigned_probes"),
					resource.TestCheckNoResourceAttr("livck_service.test", "settings.reserve_probes"),
				),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			empty,
		},
	})
}

func testAccOrganizationLocationsConfig(attrs string) string {
	return fmt.Sprintf(`
resource "livck_organization_locations" "test" {
  default_probes = ["ffm", "hel"]
%s
}`, attrs)
}

// The organization's locations: reserves in rank order, an import, reserves and
// roles changed, then omitted (kept as they are), then cleared.
func TestAccOrganizationLocations_lifecycle(t *testing.T) {
	const name = "livck_organization_locations.test"
	empty := resource.TestStep{RefreshState: true, ExpectNonEmptyPlan: false}

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testAccOrganizationLocationsConfig(`  default_reserve_probes = ["nbg", "ash"]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "id", "organization"),
					resource.TestCheckResourceAttr(name, "default_probes.#", "2"),
					resource.TestCheckResourceAttr(name, "default_reserve_probes.0", "nbg"),
					resource.TestCheckResourceAttr(name, "default_reserve_probes.1", "ash"),
					resource.TestCheckNoResourceAttr(name, "default_probe_roles"),
				),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			empty,
			{
				ResourceName:      name,
				ImportState:       true,
				ImportStateId:     "organization",
				ImportStateVerify: true,
			},
			{
				Config: testAccOrganizationLocationsConfig(`  default_reserve_probes = ["ash"]
  default_probe_roles    = { hel = "reachability" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "default_reserve_probes.#", "1"),
					resource.TestCheckResourceAttr(name, "default_probe_roles.hel", "reachability"),
				),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			{
				// Omitted reserves and roles stay as they are.
				Config: testAccOrganizationLocationsConfig(``),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "default_reserve_probes.0", "ash"),
					resource.TestCheckResourceAttr(name, "default_probe_roles.hel", "reachability"),
				),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			empty,
			{
				Config: testAccOrganizationLocationsConfig(`  default_reserve_probes = []
  default_probe_roles    = {}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(name, "default_reserve_probes.#", "0"),
					resource.TestCheckResourceAttr(name, "default_probe_roles.%", "0"),
				),
				ConfigPlanChecks: expectEmptyPlanAfterApply(),
			},
			empty,
		},
	})
}
