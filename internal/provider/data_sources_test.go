// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider_test

import (
	"context"
	"net/http"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/Josh-Archer/terraform-provider-pushover/internal/pushover"
)

// ----- pushover_sounds (acceptance) -----

// TestSoundsDataSource_ReturnsMap validates the data source returns a map of sounds.
// Requires TF_ACC and PUSHOVER_API_TOKEN to be set.
func TestSoundsDataSource_ReturnsMap(t *testing.T) {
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
					resource.TestCheckResourceAttrSet("data.pushover_sounds.all", "sounds.pushover"),
					resource.TestCheckResourceAttrSet("data.pushover_sounds.all", "sounds.none"),
				),
			},
		},
	})
}

// ----- pushover_validate_user (acceptance) -----

// TestValidateUserDataSource_RegularUser validates a real user key.
// Requires TF_ACC, PUSHOVER_API_TOKEN, and PUSHOVER_USER_KEY to be set.
func TestValidateUserDataSource_RegularUser(t *testing.T) {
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
					resource.TestCheckResourceAttr("data.pushover_validate_user.check", "id", userKey),
					resource.TestCheckResourceAttrSet("data.pushover_validate_user.check", "is_group"),
					resource.TestCheckResourceAttrSet("data.pushover_validate_user.check", "devices.#"),
				),
			},
		},
	})
}

// TestValidateUserDataSource_WithDeviceFilter validates that the device filter is accepted.
// Requires TF_ACC, PUSHOVER_API_TOKEN, and PUSHOVER_USER_KEY to be set.
func TestValidateUserDataSource_WithDeviceFilter(t *testing.T) {
	token := requireAcceptanceToken(t)
	userKey := requireAcceptanceUserKey(t)

	device := os.Getenv("PUSHOVER_DEVICE")
	if device == "" {
		client := pushover.NewClient(token)
		if baseURL := os.Getenv("PUSHOVER_API_BASE_URL"); baseURL != "" {
			client = pushover.NewClientWithBase(token, baseURL, &http.Client{})
		}
		res, err := client.ValidateUser(context.Background(), &pushover.ValidateRequest{User: userKey})
		if err != nil {
			t.Fatalf("failed to validate user %q to discover device: %v", userKey, err)
		}
		if len(res.Devices) == 0 {
			t.Skip("recipient has no registered devices and PUSHOVER_DEVICE is unset; skipping device-filter acceptance test")
		}
		device = res.Devices[0]
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "pushover" {}

data "pushover_validate_user" "filtered" {
  user_key = "` + userKey + `"
  device   = "` + device + `"
}`,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("data.pushover_validate_user.filtered", "id", userKey),
				),
			},
		},
	})
}
