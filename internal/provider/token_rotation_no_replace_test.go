// Copyright (c) Josh Archer
// SPDX-License-Identifier: MPL-2.0

package provider_test

import (
	"net/http"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const rotatedAppToken = "rotated-app-token"

// Rotating api_token on a license assignment must be an in-place update.
// A replacement would POST /licenses/assign.json again and permanently spend
// another non-refundable license credit.
func TestLicenseAssignment_APITokenChangeIsInPlaceAndSpendsNoCredit(t *testing.T) {
	var mu sync.Mutex
	assignTokens := map[string]int{}
	handler := func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/licenses/assign.json":
			if err := r.ParseForm(); err != nil {
				t.Errorf("ParseForm: %v", err)
			}
			mu.Lock()
			assignTokens[r.FormValue("token")]++
			mu.Unlock()
			writeAPI(w, `{"status":1,"request":"req-license","credits":4}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}

	base := lifecycleProviderHCL + `
resource "pushover_license_assignment" "credit" {
  user_key = "` + lifecycleUserKey + `"
  os       = "Android"
}
`
	rotated := lifecycleProviderHCL + `
resource "pushover_license_assignment" "credit" {
  user_key  = "` + lifecycleUserKey + `"
  os        = "Android"
  api_token = "` + rotatedAppToken + `"
}
`
	runLifecycle(t, handler, []resource.TestStep{
		{Config: base},
		{
			Config: rotated,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pushover_license_assignment.credit", plancheck.ResourceActionUpdate),
				},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("pushover_license_assignment.credit", "id", "user:"+lifecycleUserKey+"/Android"),
				resource.TestCheckResourceAttr("pushover_license_assignment.credit", "credits", "4"),
				resource.TestCheckResourceAttr("pushover_license_assignment.credit", "request_id", "req-license"),
			),
		},
		{
			Config:             rotated,
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
		},
	})
	mu.Lock()
	defer mu.Unlock()
	if assignTokens[lifecycleAppToken] != 1 || assignTokens[rotatedAppToken] != 0 {
		t.Fatalf("assign calls by token = %v, want exactly 1 with the original token and none after rotation", assignTokens)
	}
}

// Rotating api_token on a subscription subscriber must be an in-place update
// that re-validates with the new token. A replacement would call
// /subscriptions/migrate.json again.
func TestSubscriptionSubscriber_APITokenChangeIsInPlaceAndDoesNotMigrateAgain(t *testing.T) {
	var mu sync.Mutex
	migrateTokens := map[string]int{}
	validateTokens := map[string]int{}
	handler := func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/subscriptions/migrate.json":
			mu.Lock()
			migrateTokens[r.FormValue("token")]++
			mu.Unlock()
			writeAPI(w, `{"status":1,"request":"req-migrate","subscribed_user_key":"`+lifecycleSubKey+`"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/users/validate.json":
			mu.Lock()
			validateTokens[r.FormValue("token")]++
			mu.Unlock()
			writeAPI(w, `{"status":1,"request":"req-validate","group":0,"devices":["phone"]}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}

	base := lifecycleProviderHCL + `
resource "pushover_subscription_subscriber" "member" {
  subscription = "lifecycle-sub"
  user_key     = "` + lifecycleUserKey + `"
}
`
	rotated := lifecycleProviderHCL + `
resource "pushover_subscription_subscriber" "member" {
  subscription = "lifecycle-sub"
  user_key     = "` + lifecycleUserKey + `"
  api_token    = "` + rotatedAppToken + `"
}
`
	runLifecycle(t, handler, []resource.TestStep{
		{Config: base},
		{
			Config: rotated,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("pushover_subscription_subscriber.member", plancheck.ResourceActionUpdate),
				},
			},
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("pushover_subscription_subscriber.member", "subscribed_user_key", lifecycleSubKey),
				resource.TestCheckResourceAttr("pushover_subscription_subscriber.member", "request_id", "req-migrate"),
				func(_ *terraform.State) error {
					mu.Lock()
					defer mu.Unlock()
					if validateTokens[rotatedAppToken] == 0 {
						t.Errorf("subscriber was never validated with the rotated token; validates by token: %v", validateTokens)
					}
					return nil
				},
			),
		},
		{
			Config:             rotated,
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
		},
	})
	mu.Lock()
	defer mu.Unlock()
	if migrateTokens[lifecycleAppToken] != 1 || migrateTokens[rotatedAppToken] != 0 {
		t.Fatalf("migrate calls by token = %v, want exactly 1 with the original token and none after rotation", migrateTokens)
	}
}

// A rotated token that Pushover rejects must fail the in-place update instead
// of silently landing in state, and must still not migrate the user again.
func TestSubscriptionSubscriber_APITokenChangeRejectedTokenFailsApply(t *testing.T) {
	var mu sync.Mutex
	var migrates int
	handler := func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/subscriptions/migrate.json":
			mu.Lock()
			migrates++
			mu.Unlock()
			writeAPI(w, `{"status":1,"request":"req-migrate","subscribed_user_key":"`+lifecycleSubKey+`"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/users/validate.json":
			if r.FormValue("token") == rotatedAppToken {
				w.WriteHeader(http.StatusBadRequest)
				writeAPI(w, `{"status":0,"request":"req-validate","token":"invalid","errors":["application token is invalid"]}`)
				return
			}
			writeAPI(w, `{"status":1,"request":"req-validate","group":0,"devices":["phone"]}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}

	base := lifecycleProviderHCL + `
resource "pushover_subscription_subscriber" "member" {
  subscription = "lifecycle-sub"
  user_key     = "` + lifecycleUserKey + `"
}
`
	rotated := lifecycleProviderHCL + `
resource "pushover_subscription_subscriber" "member" {
  subscription = "lifecycle-sub"
  user_key     = "` + lifecycleUserKey + `"
  api_token    = "` + rotatedAppToken + `"
}
`
	runLifecycle(t, handler, []resource.TestStep{
		{Config: base},
		{
			Config:      rotated,
			ExpectError: regexp.MustCompile(`(?s)Failed to validate subscription subscriber.*application token is invalid`),
		},
		{
			// The rejected token was not saved, so the original config still plans nothing.
			Config:             base,
			PlanOnly:           true,
			ExpectNonEmptyPlan: false,
		},
	})
	mu.Lock()
	defer mu.Unlock()
	if migrates != 1 {
		t.Fatalf("migrate calls = %d, want 1", migrates)
	}
}
