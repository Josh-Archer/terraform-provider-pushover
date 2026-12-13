// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider_test

import (
	"os"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/Josh-Archer/terraform-provider-pushover/internal/provider"
)

// testAccProtoV6ProviderFactories are used to instantiate a provider during
// acceptance testing. The provider is configured via the api_token attribute
// or the PUSHOVER_API_TOKEN environment variable.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"pushover": providerserver.NewProtocol6WithError(provider.New("test")()),
}

// requireAcceptanceToken skips the test when TF_ACC is unset, and fails
// when TF_ACC is enabled without PUSHOVER_API_TOKEN so misconfigured
// acceptance runs cannot silently pass.
func requireAcceptanceToken(t *testing.T) string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC not set; skipping acceptance test")
	}
	token := os.Getenv("PUSHOVER_API_TOKEN")
	if token == "" {
		t.Fatal("TF_ACC is set but PUSHOVER_API_TOKEN is empty; refusing to skip acceptance test")
	}
	return token
}

// requireAcceptanceUserKey ensures TF_ACC, PUSHOVER_API_TOKEN, and
// PUSHOVER_USER_KEY are set for live acceptance tests that target a recipient.
func requireAcceptanceUserKey(t *testing.T) string {
	t.Helper()
	requireAcceptanceToken(t)
	userKey := os.Getenv("PUSHOVER_USER_KEY")
	if userKey == "" {
		t.Fatal("TF_ACC is set but PUSHOVER_USER_KEY is empty; refusing to skip acceptance test")
	}
	return userKey
}

// skipUnlessPaidTestsAllowed skips tests that exercise paid Pushover
// operations (such as assigning license credits) unless explicitly opted in
// with PUSHOVER_ALLOW_PAID_TESTS=1.
func skipUnlessPaidTestsAllowed(t *testing.T) {
	t.Helper()
	if os.Getenv("PUSHOVER_ALLOW_PAID_TESTS") != "1" {
		t.Skip("PUSHOVER_ALLOW_PAID_TESTS != 1; skipping test that can spend license credits")
	}
}

// ----- Provider configuration -----

func TestProvider_ValidConfig(t *testing.T) {
	t.Parallel()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// A valid provider config with at least one resource so Configure is invoked.
				Config: `
provider "pushover" { api_token = "test_token_abc123" }

resource "pushover_message" "probe" {
  user_key = "uABC"
  message  = "probe"
}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestProvider_MissingToken(t *testing.T) {
	t.Setenv("PUSHOVER_API_TOKEN", "")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// A resource is included so Configure is actually invoked during plan.
				Config: `
provider "pushover" {}

resource "pushover_message" "probe" {
  user_key = "uABC"
  message  = "probe"
}`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`(?i)(missing api token|api_token|PUSHOVER_API_TOKEN)`),
			},
		},
	})
}

// ----- Resource presence -----

func TestProvider_HasMessageResource(t *testing.T) {
	t.Parallel()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" { api_token = "tok" }

resource "pushover_message" "probe" {
  user_key = "uABC"
  message  = "probe"
}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestProvider_HasGroupUserResource(t *testing.T) {
	t.Parallel()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" { api_token = "tok" }

resource "pushover_group_user" "probe" {
  group_key = "gABC"
  user_key  = "uABC"
}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestProvider_HasTeamUserResource(t *testing.T) {
	t.Parallel()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" { api_token = "tok" }

resource "pushover_team_user" "probe" {
  token = "team-token"
  email = "ada@example.com"
}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestProvider_HasSubscriptionSubscriberResource(t *testing.T) {
	t.Parallel()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" { api_token = "tok" }

resource "pushover_subscription_subscriber" "probe" {
  subscription = "alerts-a1b2c3"
  user_key     = "uABC"
}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestProvider_HasLicenseAssignmentResource(t *testing.T) {
	t.Parallel()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" { api_token = "tok" }

resource "pushover_license_assignment" "probe" {
  user_key = "uABC"
}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestProvider_HasReceiptResource(t *testing.T) {
	t.Parallel()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" { api_token = "tok" }

resource "pushover_receipt" "probe" {
  receipt = "rcpt_abcdefghijklmnopqrstuvwxyz012345"
}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestProvider_HasGroupResource(t *testing.T) {
	t.Parallel()
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" { api_token = "tok" }

resource "pushover_group" "probe" {
  group_key = "gABC"
  name      = "Operations"
}`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// ----- Data source presence (acceptance; skipped unless TF_ACC is set) -----

func TestProvider_HasSoundsDataSource(t *testing.T) {
	requireAcceptanceToken(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" {}
data "pushover_sounds" "all" {}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.pushover_sounds.all", "id"),
				),
			},
		},
	})
}

func TestProvider_HasValidateUserDataSource(t *testing.T) {
	userKey := requireAcceptanceUserKey(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" {}

data "pushover_validate_user" "check" {
  user_key = "` + userKey + `"
}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.pushover_validate_user.check", "id"),
				),
			},
		},
	})
}
